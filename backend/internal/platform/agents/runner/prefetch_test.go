package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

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

func (c scopedPrefetchConnector) Connect(_ context.Context, session agents.Session) (ToolSession, error) {
	if session.MCPURL != "http://mcp/mcp" || session.CapabilityToken != "secret-capability" {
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
	for _, required := range []string{testSystemPrompt, "BEGIN_JOB", `"amount":73`} {
		if !strings.Contains(prompt, required) {
			t.Fatalf("missing %s", required)
		}
	}
	if strings.Contains(prompt, "secret-capability") || strings.Contains(prompt, "First call read_job") {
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
			result, err := r.Run(context.Background(), agents.Session{Task: testTask(), RequestID: "request", MCPURL: "http://mcp/mcp", CapabilityToken: "secret-capability"})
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
		result, err := (CLIRunner{Provider: "codex-cli", PrefetchContext: true, Connector: connector, Executor: executor}).Run(context.Background(), testSession(agents.ModelProfile{}))
		if err == nil || result.ErrorCategory != "mcp_context" || executor.name != "" {
			t.Fatalf("%+v %v", result, err)
		}
	}
}

func TestPrefetchOptOutsKeepToolDelivery(t *testing.T) {
	for _, test := range []struct {
		profileAllows, taskAllows bool
	}{{false, true}, {true, false}} {
		executor := &fakeExecutor{}
		r := CLIRunner{Provider: "codex-cli", PrefetchContext: test.profileAllows, Connector: errorConnector{err: errors.New("must not connect")}, Executor: executor}
		session := testSession(agents.ModelProfile{})
		session.Task.InlineContext = test.taskAllows
		result, err := r.Run(context.Background(), session)
		if err != nil || !result.Accepted || result.ProviderData["contextDelivery"] != "tool" {
			t.Fatalf("%+v %v", result, err)
		}
		if !strings.Contains(strings.Join(executor.args, " "), "First call read_job") {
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

// submittingProvider records each request and submits on its first turn.
type submittingProvider struct {
	session  *prefetchedAPISession
	requests []agents.ModelTurnRequest
	fetched  []int
}

func (p *submittingProvider) NextTurn(_ context.Context, request agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	p.requests = append(p.requests, request)
	p.fetched = append(p.fetched, p.session.fetches)
	return agents.ModelTurnResult{ToolCalls: []agents.ToolCall{{Name: "submit_answer", Arguments: []byte(`{"requestId":"request"}`)}}, Usage: agents.Usage{Requests: 1}}, nil
}

func TestAPIRunnerPrefetchesContextSoOneRequestDecides(t *testing.T) {
	session := &prefetchedAPISession{}
	provider := &submittingProvider{session: session}
	result, err := (APIRunner{Provider: provider, Connector: errorConnector{session: session}, PrefetchContext: true}).Run(
		context.Background(),
		testSession(agents.ModelProfile{MaxSteps: 5}),
	)
	if err != nil || !result.Accepted || result.Usage.Requests != 1 || len(provider.requests) != 1 || provider.fetched[0] != 1 || result.ProviderData["contextDelivery"] != "prefetch" {
		t.Fatalf("result=%+v err=%v requests=%d fetched=%v", result, err, len(provider.requests), provider.fetched)
	}
	first := provider.requests[0].Messages[0]
	for _, required := range []string{"BEGIN_JOB", `"amount":73`} {
		if !strings.Contains(first.Content, required) {
			t.Fatalf("prefetched prompt is missing %s", required)
		}
	}
	if strings.Contains(first.Content, "First call read_job") || len(first.CacheBoundaries) != 1 {
		t.Fatalf("conflicting prompt or boundaries %v", first.CacheBoundaries)
	}
}

func TestAPIRunnerPrefetchFailureStopsBeforeTheModel(t *testing.T) {
	for _, connector := range []MCPConnector{
		errorConnector{session: errorSession{callErr: errors.New("denied")}},
		errorConnector{session: &prefetchedAPISession{contextFixtureSession: contextFixtureSession{payload: json.RawMessage(`{"context":{"requestId":"other","amount":73}}`)}}},
		errorConnector{session: &prefetchedAPISession{contextFixtureSession: contextFixtureSession{payload: json.RawMessage(strings.Repeat("x", 65537))}}},
	} {
		provider := errorProvider{err: errors.New("model must not run")}
		session := testSession(agents.ModelProfile{MaxSteps: 5})
		result, err := (APIRunner{Provider: provider, Connector: connector, PrefetchContext: true}).Run(context.Background(), session)
		if err == nil || result.ErrorCategory != "mcp_context" || result.Usage.Requests != 0 || result.ProviderData["contextDelivery"] != "prefetch" {
			t.Fatalf("%+v %v", result, err)
		}
	}
}

func TestAPIRunnerPrefetchOptOutsKeepToolDelivery(t *testing.T) {
	for _, test := range []struct {
		profileAllows, taskAllows bool
	}{{false, true}, {true, false}} {
		tools := &prefetchedAPISession{}
		session := testSession(agents.ModelProfile{MaxSteps: 5})
		session.Task.InlineContext = test.taskAllows
		provider := &submittingProvider{session: tools}
		result, err := (APIRunner{Provider: provider, Connector: errorConnector{session: tools}, PrefetchContext: test.profileAllows}).Run(context.Background(), session)
		if err != nil || !result.Accepted || provider.fetched[0] != 0 || result.ProviderData["contextDelivery"] != "tool" {
			t.Fatalf("%+v %v fetched=%v", result, err, provider.fetched)
		}
		if first := provider.requests[0].Messages[0].Content; !strings.Contains(first, "First call read_job") {
			t.Fatalf("%+v: unexpected first prompt", test)
		}
	}
}

// A runtime that cannot read the context with a tool gets it inline whatever the profile
// and the task prefer.
func TestAntigravityAlwaysGetsTheContextInline(t *testing.T) {
	session := testSession(agents.ModelProfile{})
	session.Task.InlineContext = false
	if delivery := (CLIRunner{Provider: "antigravity-cli"}).contextDelivery(session); delivery != "prefetch" {
		t.Fatalf("delivery = %q", delivery)
	}
}

func TestPrefetchAppliesTheTaskCheck(t *testing.T) {
	r := CLIRunner{Connector: errorConnector{session: contextFixtureSession{}}}
	session := testSession(agents.ModelProfile{})
	if got, err := r.prefetchContext(context.Background(), session); err != nil || !strings.Contains(string(got), `"amount":73`) {
		t.Fatalf("context rejected or rewritten: %s %v", got, err)
	}
	want := errors.New("stale job")
	session.Task.CheckContext = func(json.RawMessage) error { return want }
	if _, err := r.prefetchContext(context.Background(), session); !errors.Is(err, want) {
		t.Fatalf("context the task rejects was accepted: %v", err)
	}
}

// Both deliveries trim the context, and only the context.
func TestTaskTrimsContextForToolCallsAndPrefetch(t *testing.T) {
	const trimmed = `{"context":{"requestId":"request"}}`
	session := testSession(agents.ModelProfile{})
	session.Task.TrimContext = func(json.RawMessage) json.RawMessage { return json.RawMessage(trimmed) }
	api := trimmedContextSession{ToolSession: submitOnlySession{}, task: session.Task}
	got, accepted, err := api.Call(context.Background(), agents.ToolCall{Name: "read_job"})
	if err != nil || accepted || string(got) != trimmed {
		t.Fatal(string(got), accepted, err)
	}
	if got, _, err = api.Call(context.Background(), agents.ToolCall{Name: "look_up"}); err != nil || string(got) == trimmed {
		t.Fatal("another tool's result was trimmed", string(got), err)
	}
	got, err = (CLIRunner{Connector: errorConnector{session: contextFixtureSession{}}}).prefetchContext(context.Background(), session)
	if err != nil || string(got) != trimmed {
		t.Fatal(string(got), err)
	}
	failing := trimmedContextSession{ToolSession: errorSession{callErr: errors.New("denied")}, task: session.Task}
	if _, _, err = failing.Call(context.Background(), agents.ToolCall{Name: "read_job"}); err == nil {
		t.Fatal("underlying error swallowed")
	}
}
