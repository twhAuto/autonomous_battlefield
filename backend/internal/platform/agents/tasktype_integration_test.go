// Runs a task type that this repository does not have from creation to report, on the
// platform's own code: what a service must supply is all in this file.

package agents_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/dispatch"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/profile"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/toolserver"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/worker"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

const riddleType = "riddle"

type riddle struct {
	Question string `json:"question"`
}

type riddleAnswer struct {
	RequestID string `json:"requestId"`
	Answer    string `json:"answer,omitempty"`
}

type riddleContext struct {
	Context struct {
		RequestID string `json:"requestId"`
		riddle
	} `json:"context"`
}

type riddleVerdict struct {
	Accepted bool `json:"accepted"`
}

// riddleTask is what the worker asks of a model.
func riddleTask(claim agents.Claim) (agents.Task, error) {
	var input riddle
	err := json.Unmarshal(claim.Input, &input)
	return agents.Task{
		SystemPrompt: "Solve the riddle.",
		FirstMessage: func(json.RawMessage) agents.Message {
			return agents.Message{Role: "user", Content: "Hint: it has " + fmt.Sprint(len(input.Question)) + " letters"}
		},
		Tools: []string{"get_riddle", "submit_solution"}, ContextTool: "get_riddle", SubmitTool: "submit_solution", MaxSteps: 4,
	}, err
}

// riddleTools is what the gateway offers that model.
func riddleTools(store *tasks.Store) func() *mcp.Server {
	return func() *mcp.Server {
		server := mcp.NewServer(&mcp.Implementation{Name: "riddles", Version: "1"}, nil)
		mcp.AddTool(server, &mcp.Tool{Name: "get_riddle"}, func(ctx context.Context, _ *mcp.CallToolRequest, input riddleAnswer) (*mcp.CallToolResult, riddleContext, error) {
			var output riddleContext
			if err := toolserver.Authorize(ctx, input.RequestID); err != nil {
				return nil, output, err
			}
			task, err := store.Get(ctx, input.RequestID)
			if err != nil {
				return nil, output, err
			}
			output.Context.RequestID = task.ID
			return nil, output, json.Unmarshal(task.Input, &output.Context.riddle)
		})
		mcp.AddTool(server, &mcp.Tool{Name: "submit_solution"}, func(ctx context.Context, _ *mcp.CallToolRequest, input riddleAnswer) (*mcp.CallToolResult, riddleVerdict, error) {
			if err := toolserver.Authorize(ctx, input.RequestID); err != nil {
				return nil, riddleVerdict{}, err
			}
			if input.Answer != "echo" {
				return nil, riddleVerdict{}, store.Reject(ctx, input.RequestID, 2, "wrong_answer")
			}
			accepted, err := store.Answer(ctx, input.RequestID, input.Answer)
			return nil, riddleVerdict{Accepted: accepted}, err
		})
		return server
	}
}

// solver is a model that reads the riddle and then tries its answers in turn.
type solver struct {
	t         *testing.T
	requestID string
	answers   []string
	turns     int
}

func (s *solver) NextTurn(_ context.Context, request agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	call := agents.ToolCall{ID: "call", Name: "get_riddle"}
	input := riddleAnswer{RequestID: s.requestID}
	if s.turns > 0 {
		call.Name, input.Answer = "submit_solution", s.answers[min(s.turns, len(s.answers))-1]
		if read := request.Messages[2].Content; !strings.Contains(read, "speaks without a mouth") {
			s.t.Errorf("the model read %s", read)
		}
	}
	s.turns++
	call.Arguments, _ = json.Marshal(input)
	return agents.ModelTurnResult{ToolCalls: []agents.ToolCall{call}, Usage: agents.Usage{Requests: 1}}, nil
}

func riddleDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("tasktype_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	location, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	query := location.Query()
	query.Set("search_path", schema)
	location.RawQuery = query.Encode()
	if _, err = postgres.Migrate(ctx, location.String(), migrations.Files, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, location.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// noDecisions stands for the battle decisions, which have a queue of their own.
type noDecisions struct{}

func (noDecisions) Claim(context.Context, tasks.Worker) (tasks.Record, error) {
	return tasks.Record{}, tasks.ErrNone
}

func (noDecisions) Finish(context.Context, string, tasks.Report) (tasks.Record, error) {
	return tasks.Record{}, tasks.ErrNotFound
}

func TestANewTaskTypeNeedsNoPlatformCode(t *testing.T) {
	store := tasks.NewStore(riddleDatabase(t))
	dispatcher, err := dispatch.New(dispatch.Config{
		CapabilitySecret: "signing-secret", WorkerSecret: "worker-secret", Enabled: func(context.Context) (bool, error) { return true, nil },
		Tasks: store, Decisions: noDecisions{}, DecisionType: "decision", Logger: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", toolserver.Handler(toolserver.Config{Secret: "signing-secret", Tools: map[string]func() *mcp.Server{riddleType: riddleTools(store)}}))
	mux.Handle("/internal/agent/", http.StripPrefix("/internal/agent", dispatcher.Handler()))
	gateway := httptest.NewServer(mux)
	defer gateway.Close()

	for i, tc := range []struct {
		answers          []string
		status, category string
		turns            int
	}{
		{[]string{"wind", "echo"}, tasks.StatusSucceeded, "", 3},
		{[]string{"wind", "rain"}, tasks.StatusFailed, "wrong_answer", 4}, // the task closes at the second wrong answer, the model at its step limit
	} {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", i+1)
		if _, err := store.Create(t.Context(), tasks.New{
			ID: id, Type: riddleType, OwnerID: "sphinx", ProfileID: "thinker", Runtime: "api",
			Input: riddle{Question: "What speaks without a mouth?"}, StartWithin: time.Minute, RunWithin: time.Minute,
		}); err != nil {
			t.Fatal(err)
		}
		model := &solver{t: t, requestID: id, answers: tc.answers}
		runWorkerUntilDone(t, store, gateway.URL, id, model)
		record, err := store.Get(t.Context(), id)
		if err != nil || record.Status != tc.status || record.ErrorCategory != tc.category || model.turns != tc.turns {
			t.Errorf("answers %v: %+v (%v) after %d turns", tc.answers, record, err, model.turns)
		}
		if tc.status == tasks.StatusSucceeded && string(record.Answer) != `"echo"` {
			t.Errorf("stored answer %s", record.Answer)
		}
	}

	// A token for another type opens nothing here, even for an ID that exists.
	token, err := capability.Mint("signing-secret", capability.Grant{TaskType: "decision", RequestID: "00000000-0000-4000-8000-000000000001"}, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if session, err := (runner.MCPClient{}).Connect(t.Context(), agents.Session{MCPURL: gateway.URL + "/mcp", CapabilityToken: token}); err == nil {
		_ = session.Close()
		t.Error("another type's token opened the riddle tools")
	}
}

// runWorkerUntilDone runs the worker that a deployment would run until it has reported on the
// task, and requires the report to be stored.
func runWorkerUntilDone(t *testing.T, store *tasks.Store, gatewayURL, id string, model agents.TurnProvider) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	reported := &reportWatcher{done: stop}
	executor := &worker.Executor{
		TaskTypes: worker.TaskTypes{riddleType: riddleTask}, MCPURL: gatewayURL + "/mcp", Secret: "worker-secret", WorkerID: "worker", Concurrency: 1,
		Profiles: profile.NewRegistry("cluster", []agents.ModelProfile{
			{ID: "thinker", DisplayName: "Thinker", Provider: "openai", Runtime: "api", Scope: "cluster", Model: "model", Enabled: true, MaxSteps: 12, MaxOutputTokens: 100},
		}),
		Client: &http.Client{Transport: reported}, Logger: slog.New(slog.DiscardHandler),
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) { return runner.APIRunner{Provider: model}, nil },
	}
	if err := executor.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if reported.status != http.StatusOK {
		t.Fatalf("the report on %s got status %d", id, reported.status)
	}
	if _, err := store.Claim(t.Context(), tasks.Worker{ID: "worker", Types: []string{riddleType}, ProfileIDs: []string{"thinker"}}); !errors.Is(err, tasks.ErrNone) {
		t.Fatalf("a task is still waiting: %v", err)
	}
}

// reportWatcher stops the worker once the gateway has answered its report.
type reportWatcher struct {
	done   func()
	status int
}

func (w *reportWatcher) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := http.DefaultTransport.RoundTrip(request)
	if err == nil && strings.HasSuffix(request.URL.Path, "/finish") {
		w.status = response.StatusCode
		defer w.done()
	}
	return response, err
}
