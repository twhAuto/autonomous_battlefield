// Checks the background-generation tools through both runners, and their capability scoping.

package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/generation"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
)

type draftRepo struct {
	draft generation.Input
	value string
	fail  error
}

func (r *draftRepo) Draft(_ context.Context, id string) (generation.Input, error) {
	if id != "draft" {
		return generation.Input{}, generation.ErrNotFound
	}
	return r.draft, r.fail
}
func (r *draftRepo) Submit(_ context.Context, id, value string) (bool, error) {
	if id != "draft" {
		return false, generation.ErrNotFound
	}
	if value == "" {
		return false, generation.ErrInvalid
	}
	r.value = value
	return true, r.fail
}

type generationProvider struct {
	t    *testing.T
	turn int
}

func (p *generationProvider) NextTurn(_ context.Context, r agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	p.turn++
	if strings.Contains(r.SystemPrompt, "submit_strategy_plan") || !strings.Contains(r.SystemPrompt, "submit_faction_background") || len(r.Tools) != 2 {
		p.t.Fatal("generation exposed battle tools")
	}
	for _, tool := range r.Tools {
		if tool.Name != "get_background_context" && tool.Name != "submit_faction_background" {
			p.t.Fatal(tool.Name)
		}
	}
	call := agents.ToolCall{ID: "context", Name: "get_background_context", Arguments: json.RawMessage(`{"requestId":"draft"}`)}
	if p.turn == 2 {
		all, _ := json.Marshal(r.Messages)
		if !strings.Contains(string(all), "Old roots") {
			p.t.Fatal("draft not delivered")
		}
		call = agents.ToolCall{ID: "submit", Name: "submit_faction_background", Arguments: json.RawMessage(`{"requestId":"draft","background":"A new history"}`)}
	}
	return agents.ModelTurnResult{ToolCalls: []agents.ToolCall{call}}, nil
}

type generationCLI struct {
	t        *testing.T
	endpoint string
}

func (e generationCLI) Run(ctx context.Context, _ string, args, env []string, _ string) ([]byte, error) {
	prompt := args[len(args)-1]
	if !strings.Contains(prompt, "get_background_context") || strings.Contains(prompt, "submit_strategy_plan") {
		e.t.Fatal("wrong CLI instruction/tools")
	}
	token := ""
	for _, v := range env {
		if strings.HasPrefix(v, "BATTLEFIELD_MCP_AUTHORIZATION=Bearer ") {
			token = strings.TrimPrefix(v, "BATTLEFIELD_MCP_AUTHORIZATION=Bearer ")
		}
	}
	client, err := (runner.MCPClient{}).Connect(ctx, agents.Session{Task: jobs.BackgroundTask("draft"), MCPURL: e.endpoint, CapabilityToken: token})
	if err != nil {
		return nil, err
	}
	defer client.Close()
	payload, _, err := client.Call(ctx, agents.ToolCall{Name: "get_background_context", Arguments: json.RawMessage(`{"requestId":"draft"}`)})
	if err != nil {
		return nil, err
	}
	if !strings.Contains(string(payload), "Old roots") {
		e.t.Fatal(string(payload))
	}
	_, ok, err := client.Call(ctx, agents.ToolCall{Name: "submit_faction_background", Arguments: json.RawMessage(`{"requestId":"draft","background":"A new history"}`)})
	if err == nil && !ok {
		return nil, errors.New("submission not accepted")
	}
	return []byte(`{"type":"turn.completed"}`), err
}
func TestGenerationThroughAPIAndCLITools(t *testing.T) {
	for _, runtime := range []string{"api", "cli"} {
		t.Run(runtime, func(t *testing.T) {
			checkGenerationThroughRuntime(t, runtime)
		})
	}
}

// checkGenerationThroughRuntime drafts a background through the API or CLI runner, then
// requires the draft-scoped capability to refuse other requests and empty submissions.
func checkGenerationThroughRuntime(t *testing.T, runtime string) {
	t.Helper()
	repo := &draftRepo{draft: generation.Input{Name: "Northwind", Doctrine: "Defend", Background: "Old roots"}}
	server := httptest.NewServer(New(&fakeRepository{}, "secret", nil).WithDrafts(repo).Handler())
	defer server.Close()
	token, err := capability.Mint("secret", capability.Grant{TaskType: jobs.BackgroundType, RequestID: "draft"}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	session := agents.Session{Task: jobs.BackgroundTask("draft"), RequestID: "draft", MCPURL: server.URL, CapabilityToken: token, Profile: agents.ModelProfile{MaxSteps: 3, MaxOutputTokens: 1000}}
	var executor agents.Runner = runner.APIRunner{Provider: &generationProvider{t: t}}
	if runtime == "cli" {
		executor = runner.CLIRunner{Provider: "codex-cli", Executor: generationCLI{t: t, endpoint: server.URL}}
	}
	result, err := executor.Run(context.Background(), session)
	if err != nil || !result.Accepted || repo.value != "A new history" {
		t.Fatal(result, err, repo.value)
	}
	client, err := (runner.MCPClient{}).Connect(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, call := range []agents.ToolCall{
		{Name: "get_background_context", Arguments: json.RawMessage(`{"requestId":"other"}`)},
		{Name: "submit_faction_background", Arguments: json.RawMessage(`{"requestId":"other","background":"attack"}`)},
		{Name: "submit_faction_background", Arguments: json.RawMessage(`{"requestId":"draft","background":""}`)},
	} {
		_, accepted, err := client.Call(context.Background(), call)
		if err != nil || accepted {
			t.Fatal(accepted, err)
		}
	}
}

// Each token opens the tools of its own task type, also when both types have a task with the ID.
func TestTokensOpenOnlyTheToolsOfTheirType(t *testing.T) {
	server := httptest.NewServer(New(&fakeRepository{record: compactRecord()}, "secret", nil).WithDrafts(&draftRepo{}).Handler())
	defer server.Close()
	connect := func(taskType, requestID string, task agents.Task) (runner.ToolSession, error) {
		token, err := capability.Mint("secret", capability.Grant{TaskType: taskType, RequestID: requestID}, time.Now().Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		return (runner.MCPClient{}).Connect(t.Context(), agents.Session{Task: task, MCPURL: server.URL, CapabilityToken: token})
	}
	decision, background := jobs.DecisionTask(ai.DecisionRequest{RequestID: "sample"}), jobs.BackgroundTask("draft")
	for name, tc := range map[string]struct {
		taskType, requestID, tool string
		task                      agents.Task
		opens                     bool
	}{
		"decision token, decision tool":     {jobs.DecisionType, "sample", "get_decision_context", decision, true},
		"decision token, background tool":   {jobs.DecisionType, "draft", "get_background_context", background, false},
		"background token, background tool": {jobs.BackgroundType, "draft", "get_background_context", background, true},
		"background token, decision tool":   {jobs.BackgroundType, "sample", "get_decision_context", decision, false},
	} {
		client, err := connect(tc.taskType, tc.requestID, tc.task)
		if err != nil {
			t.Fatal(name, err)
		}
		payload, _, err := client.Call(t.Context(), agents.ToolCall{Name: tc.tool, Arguments: json.RawMessage(`{"requestId":"` + tc.requestID + `"}`)})
		if opens := err == nil && strings.Contains(string(payload), `"context"`); opens != tc.opens {
			t.Errorf("%s: %s %v", name, payload, err)
		}
		_ = client.Close()
	}
	// A gateway without backgrounds has no tools for them.
	request := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	token, _ := capability.Mint("secret", capability.Grant{TaskType: jobs.BackgroundType, RequestID: "draft"}, time.Now().Add(time.Minute))
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	New(&fakeRepository{}, "secret", nil).Handler().ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Errorf("no background tools: status %d", response.Code)
	}
}
