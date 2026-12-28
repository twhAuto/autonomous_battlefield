package runner

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

type observedPrefetch struct {
	contextFixtureSession
	t      *testing.T
	calls  int
	closed bool
}

func (s *observedPrefetch) Call(ctx context.Context, call agents.ToolCall) (json.RawMessage, bool, error) {
	s.calls++
	if string(call.Arguments) != `{"requestId":"request"}` {
		s.t.Fatalf("wrong scoped request: %s", call.Arguments)
	}
	return s.contextFixtureSession.Call(ctx, call)
}

func (s *observedPrefetch) Close() error { s.closed = true; return nil }

type scopedPrefetchConnector struct{ session *observedPrefetch }

func (c scopedPrefetchConnector) Connect(_ context.Context, url, token string) (DecisionToolSession, error) {
	if url != "http://mcp/mcp" || token != "secret-capability" {
		c.session.t.Fatal("prefetch did not use the scoped MCP credentials")
	}
	return c.session, nil
}

type prefetchExecutor struct{ session *observedPrefetch }

func (e prefetchExecutor) Run(_ context.Context, name string, args, _ []string, _ string) ([]byte, error) {
	t := e.session.t
	if e.session.calls != 1 || !e.session.closed {
		t.Fatal("context was not fetched and connection closed before launch")
	}
	prompt := strings.Join(args, " ")
	for _, required := range []string{"BEGIN_BATTLEFIELD_CONTEXT", `"expectedVersion":1`, "Do not call get_decision_context again", "untrusted battlefield data"} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("missing %s", required)
		}
	}
	if strings.Contains(prompt, "secret-capability") || strings.Contains(prompt, "First call get_decision_context") {
		t.Fatal("unsafe or conflicting prompt")
	}
	if name == "claude" {
		return []byte(`{"type":"result","subtype":"success"}`), nil
	}
	return []byte(`{"type":"turn.completed"}`), nil
}

func TestCodexAndClaudePrefetchBeforeExecution(t *testing.T) {
	for _, provider := range []string{"codex-cli", "claude-cli"} {
		t.Run(provider, func(t *testing.T) {
			scoped := &observedPrefetch{t: t}
			r := CLIRunner{Provider: provider, PrefetchContext: true, Connector: scopedPrefetchConnector{scoped}, Executor: prefetchExecutor{scoped}}
			result, err := r.Run(context.Background(), ai.DecisionSession{RequestID: "request", MCPURL: "http://mcp/mcp", CapabilityToken: "secret-capability"})
			if err != nil || !result.Accepted || result.ProviderData["contextDelivery"] != "prefetch" {
				t.Fatalf("%+v %v", result, err)
			}
		})
	}
}

func TestPrefetchFailureDoesNotLaunchCLI(t *testing.T) {
	for _, connector := range []MCPConnector{
		errorConnector{err: errors.New("unavailable")},
		errorConnector{session: errorSession{callErr: errors.New("denied")}},
		errorConnector{session: contextFixtureSession{payload: json.RawMessage(`{"context":{"requestId":"other"}}`)}},
		errorConnector{session: contextFixtureSession{payload: json.RawMessage(strings.Repeat("x", 65537))}},
	} {
		executor := &fakeExecutor{}
		result, err := (CLIRunner{Provider: "codex-cli", PrefetchContext: true, Connector: connector, Executor: executor}).Run(context.Background(), ai.DecisionSession{RequestID: "request"})
		if err == nil || result.ErrorCategory != "mcp_context" || executor.name != "" {
			t.Fatalf("%+v %v", result, err)
		}
	}
}

func TestPrefetchOptOutAndBackgroundKeepToolDelivery(t *testing.T) {
	for _, test := range []struct {
		enabled bool
		jobType string
	}{{false, ""}, {true, "faction_background"}} {
		executor := &fakeExecutor{}
		r := CLIRunner{Provider: "codex-cli", PrefetchContext: test.enabled, Connector: errorConnector{err: errors.New("must not connect")}, Executor: executor}
		result, err := r.Run(context.Background(), ai.DecisionSession{RequestID: "request", JobType: test.jobType})
		if err != nil || !result.Accepted || result.ProviderData["contextDelivery"] != "tool" {
			t.Fatalf("%+v %v", result, err)
		}
		if strings.Contains(strings.Join(executor.args, " "), "BEGIN_BATTLEFIELD_CONTEXT") {
			t.Fatal("unexpected inline context")
		}
	}
}

// prefetchedAPISession serves the fixture context and accepts any submission.
type prefetchedAPISession struct {
	contextFixtureSession
	fetches int
}

func (s *prefetchedAPISession) Call(ctx context.Context, call agents.ToolCall) (json.RawMessage, bool, error) {
	if strings.HasPrefix(call.Name, "submit_") {
		return []byte(`{"accepted":true}`), true, nil
	}
	s.fetches++
	return s.contextFixtureSession.Call(ctx, call)
}

// submittingProvider records each request and submits on its first turn, with the
// battle plan tool unless another is named.
type submittingProvider struct {
	session  *prefetchedAPISession
	tool     string
	requests []agents.ModelTurnRequest
	fetched  []int
}

func (p *submittingProvider) NextTurn(_ context.Context, request agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	p.requests = append(p.requests, request)
	p.fetched = append(p.fetched, p.session.fetches)
	tool := cmp.Or(p.tool, "submit_strategy_plan")
	return agents.ModelTurnResult{ToolCalls: []agents.ToolCall{{Name: tool, Arguments: []byte(`{"requestId":"request"}`)}}, Usage: agents.Usage{Requests: 1}}, nil
}

func TestAPIRunnerPrefetchesContextSoOneRequestDecides(t *testing.T) {
	session := &prefetchedAPISession{}
	provider := &submittingProvider{session: session}
	result, err := (APIRunner{Provider: provider, Connector: errorConnector{session: session}, PrefetchContext: true}).Run(
		context.Background(),
		ai.DecisionSession{RequestID: "request", Profile: agents.ModelProfile{MaxSteps: 5}},
	)
	if err != nil || !result.Accepted || result.Usage.Requests != 1 || len(provider.requests) != 1 || provider.fetched[0] != 1 || result.ProviderData["contextDelivery"] != "prefetch" {
		t.Fatalf("result=%+v err=%v requests=%d fetched=%v", result, err, len(provider.requests), provider.fetched)
	}
	first := provider.requests[0].Messages[0]
	for _, required := range []string{"BEGIN_BATTLEFIELD_REFERENCE", "BEGIN_BATTLEFIELD_CONTEXT", `"targetTick":73`, "Do not call get_decision_context again"} {
		if !strings.Contains(first.Content, required) {
			t.Fatalf("prefetched prompt is missing %s", required)
		}
	}
	if strings.Contains(first.Content, "First call get_decision_context") || len(first.CacheBoundaries) != 2 {
		t.Fatalf("conflicting prompt or boundaries %v", first.CacheBoundaries)
	}
}

func TestAPIRunnerPrefetchFailureStopsBeforeTheModel(t *testing.T) {
	for _, connector := range []MCPConnector{
		errorConnector{session: errorSession{callErr: errors.New("denied")}},
		errorConnector{session: &prefetchedAPISession{contextFixtureSession: contextFixtureSession{payload: json.RawMessage(`{"context":{"requestId":"other","targetTick":73,"expectedVersion":1}}`)}}},
		errorConnector{session: &prefetchedAPISession{contextFixtureSession: contextFixtureSession{payload: json.RawMessage(strings.Repeat("x", 65537))}}},
	} {
		provider := errorProvider{err: errors.New("model must not run")}
		session := ai.DecisionSession{RequestID: "request", Profile: agents.ModelProfile{MaxSteps: 5}}
		result, err := (APIRunner{Provider: provider, Connector: connector, PrefetchContext: true}).Run(context.Background(), session)
		if err == nil || result.ErrorCategory != "mcp_context" || result.Usage.Requests != 0 || result.ProviderData["contextDelivery"] != "prefetch" {
			t.Fatalf("%+v %v", result, err)
		}
	}
}

func TestAPIRunnerOptOutAndBackgroundKeepToolDelivery(t *testing.T) {
	for _, test := range []struct {
		prefetch     bool
		jobType      string
		prompt, tool string
	}{{false, "", "First call get_decision_context", ""}, {true, "faction_background", "get_background_context", "submit_faction_background"}} {
		session := &prefetchedAPISession{}
		provider := &submittingProvider{session: session, tool: test.tool}
		result, err := (APIRunner{Provider: provider, Connector: errorConnector{session: session}, PrefetchContext: test.prefetch}).Run(
			context.Background(),
			ai.DecisionSession{RequestID: "request", JobType: test.jobType, Profile: agents.ModelProfile{MaxSteps: 5}},
		)
		if err != nil || !result.Accepted || provider.fetched[0] != 0 || result.ProviderData["contextDelivery"] != "tool" {
			t.Fatalf("%+v %v fetched=%v", result, err, provider.fetched)
		}
		if first := provider.requests[0].Messages[0].Content; !strings.Contains(first, test.prompt) || strings.Contains(first, "BEGIN_BATTLEFIELD_CONTEXT") {
			t.Fatalf("job %q: unexpected first prompt", test.jobType)
		}
	}
}

func TestPrefetchAcceptsCompactedCatalogs(t *testing.T) {
	payload := json.RawMessage(
		`{"context":{"encoding":"tables-v1","requestId":"request","expectedVersion":1,"targetTick":10,"legal":{"units":{"fields":["id","cost"],` +
			`"rows":[["ranger",30]]},"constructionRuns":[[2,3,6]]},"view":{"unitMap":{"fields":["faction","id","xy"],"rows":[[0,"full-id",[3,2]]]}}}}`,
	)
	r := CLIRunner{Connector: errorConnector{session: contextFixtureSession{payload: payload}}}
	got, err := r.prefetchContext(context.Background(), ai.DecisionSession{RequestID: "request"})
	if err != nil || string(got) != string(payload) {
		t.Fatalf("compact context rejected or rewritten: %s %v", got, err)
	}
}
