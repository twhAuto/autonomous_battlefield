// Checks model job claiming, concurrency limits, runner selection, cancellation outcomes,
// and usage-report retries.

package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/profile"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
)

// testJobs builds each task from the claim's own fields, which only the job type knows.
func testJobs() Jobs {
	task := func(kind string) JobType {
		return JobType{Name: kind, Task: func(claim json.RawMessage) (agents.Task, error) {
			var value struct{ Question string }
			err := json.Unmarshal(claim, &value)
			return agents.Task{SystemPrompt: kind + ": " + value.Question}, err
		}}
	}
	return Jobs{Decision: task("answer"), Generation: task("write")}
}

type fakeRunner struct {
	result agents.Result
	err    error
}

type runnerFunc func(context.Context, agents.Session) (agents.Result, error)

func (f runnerFunc) Run(ctx context.Context, session agents.Session) (agents.Result, error) {
	return f(ctx, session)
}

type agentRoundTrip func(*http.Request) (*http.Response, error)

func (f agentRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type usageReportingTransport struct {
	cancel context.CancelFunc
	claims *atomic.Int32
	usage  *atomic.Int32
}

func (transport usageReportingTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.Header.Get("Authorization") != "Bearer secret" {
		return agentResponse(http.StatusUnauthorized, ""), nil
	}
	switch request.URL.Path {
	case "/internal/agent/claim":
		return transport.claimResponse(request), nil
	case "/internal/agent/usage":
		transport.usage.Add(1)
		transport.cancel()
	}
	return agentResponse(http.StatusNoContent, ""), nil
}

func (transport usageReportingTransport) claimResponse(request *http.Request) *http.Response {
	var claimRequest struct {
		ProfileIDs        []string `json:"profileIds"`
		WaitSeconds       int      `json:"waitSeconds"`
		APIModelSelection bool     `json:"apiModelSelection"`
		JobTypes          []string `json:"jobTypes"`
	}
	if json.NewDecoder(request.Body).Decode(&claimRequest) != nil || len(claimRequest.ProfileIDs) != 1 || claimRequest.ProfileIDs[0] != "profile" || claimRequest.WaitSeconds < 1 ||
		!claimRequest.APIModelSelection || !slices.Equal(claimRequest.JobTypes, []string{"answer", "write"}) {
		return agentResponse(http.StatusBadRequest, "")
	}
	if transport.claims.Add(1) != 1 {
		return agentResponse(http.StatusNoContent, "")
	}
	return agentResponse(http.StatusOK, `{"capabilityToken":"server-issued-capability","requestId":"request","profileId":"profile","question":"Why?"}`)
}

func agentResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func (r fakeRunner) Run(context.Context, agents.Session) (agents.Result, error) {
	return r.result, r.err
}

func TestWorkerClaimsRunsAndReportsUsage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var claims atomic.Int32
	var usage atomic.Int32
	client := &http.Client{Transport: usageReportingTransport{cancel: cancel, claims: &claims, usage: &usage}}
	profiles := profile.NewRegistry(
		"cluster",
		[]agents.ModelProfile{{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, MaxSteps: 1, MaxOutputTokens: 1}},
	)
	worker := &Executor{
		Jobs:            testJobs(),
		MCPURL:          "http://mcp/mcp",
		Secret:          "secret",
		WorkerID:        "agent",
		Profiles:        profiles,
		PollInterval:    time.Millisecond,
		DecisionTimeout: time.Second,
		Concurrency:     2,
		Client:          client,
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
			return runnerFunc(func(_ context.Context, session agents.Session) (agents.Result, error) {
				if session.Task.SystemPrompt != "answer: Why?" || session.MCPURL != "http://mcp/mcp" {
					t.Errorf("session = %+v", session)
				}
				return agents.Result{Accepted: true, Usage: agents.Usage{Requests: 1}}, nil
			}), nil
		},
	}
	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if usage.Load() != 1 {
		t.Fatalf("usage=%d", usage.Load())
	}
}

func TestWorkerNeedsItsSettings(t *testing.T) {
	for want, worker := range map[string]*Executor{
		"concurrency": {Jobs: testJobs()},
		"job types":   {Concurrency: 1},
		"registry":    {Concurrency: 1, Jobs: testJobs()},
	} {
		if err := worker.Run(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("worker without %s: %v", want, err)
		}
	}
}

func TestDefaultRunnerFollowsTheProfile(t *testing.T) {
	if _, err := defaultRunner(agents.ModelProfile{Runtime: "api", Provider: "unknown"}); err == nil {
		t.Fatal("unknown provider accepted")
	}
	for _, profile := range []agents.ModelProfile{
		{Runtime: "cli", Provider: "claude-cli"},
		{Runtime: "cli", Provider: "codex-cli"},
		{Runtime: "api", Provider: "openai"},
		{Runtime: "api", Provider: "gemini"},
		{Runtime: "api", Provider: "anthropic"},
	} {
		if decisionRunner, err := defaultRunner(profile); err != nil || decisionRunner == nil {
			t.Fatalf("profile=%#v err=%v", profile, err)
		}
	}
	t.Setenv("RUNNER_KEY", "key")
	apiProfile := agents.ModelProfile{Runtime: "api", Provider: "anthropic", CredentialEnvironmentVariable: "RUNNER_KEY", Model: "claude-opus-5-5", ReasoningEffort: "high"}
	decisionRunner, err := defaultRunner(apiProfile)
	apiRunner, ok := decisionRunner.(runner.APIRunner)
	if err != nil || !ok || !apiRunner.PrefetchContext {
		t.Fatalf("API runner=%#v err=%v, want a prefetching runner", decisionRunner, err)
	}
	if provider := apiRunner.Provider.(*providers.Anthropic); provider.APIKey != "key" || provider.Model != "claude-opus-5-5" || provider.ReasoningEffort != "high" {
		t.Fatalf("API provider=%+v", provider)
	}
	decisionRunner, err = defaultRunner(agents.ModelProfile{Runtime: "cli", Provider: "codex-cli", Model: "gpt-5.6-luna"})
	cliRunner, ok := decisionRunner.(runner.CLIRunner)
	if err != nil || !ok || cliRunner.Model != "gpt-5.6-luna" || !cliRunner.PrefetchContext {
		t.Fatalf("CLI runner=%#v err=%v", decisionRunner, err)
	}
	optOut := false
	decisionRunner, _ = defaultRunner(agents.ModelProfile{Runtime: "cli", Provider: "codex-cli", PrefetchContext: &optOut})
	if decisionRunner.(runner.CLIRunner).PrefetchContext {
		t.Fatal("explicit prefetchContext: false still prefetched")
	}
	apiProfile.PrefetchContext = &optOut
	if decisionRunner, _ = defaultRunner(apiProfile); decisionRunner.(runner.APIRunner).PrefetchContext {
		t.Fatal("explicit prefetchContext: false still prefetched an API decision")
	}
}

func TestRunnerOutcomeClassifiesDeadlineAndCompletion(t *testing.T) {
	deadlineContext, cancelDeadline := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelDeadline()
	canceledContext, cancel := context.WithCancel(context.Background())
	cancel()
	for _, test := range []struct {
		name     string
		ctx      context.Context
		err      error
		accepted bool
		want     string
	}{
		{name: "deadline", ctx: deadlineContext, err: errors.New("killed"), want: "deadline_exceeded"},
		{name: "canceled", ctx: canceledContext, err: errors.New("killed"), want: "canceled"},
		{name: "execution", ctx: context.Background(), err: errors.New("failed"), want: "execution_error"},
		{name: "not accepted", ctx: context.Background(), want: "not_accepted"},
		{name: "completed", ctx: context.Background(), accepted: true, want: "completed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := runnerOutcome(test.ctx, test.err, test.accepted); got != test.want {
				t.Fatalf("runnerOutcome()=%q want %q", got, test.want)
			}
		})
	}
}

func TestWorkerDoesNotClaimBeyondAvailableConcurrency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var claims atomic.Int32
	client := &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/claim") {
			id := claims.Add(1)
			body, _ := json.Marshal(job{CapabilityToken: "server-issued-capability", RequestID: fmt.Sprintf("request-%d", id), ProfileID: "profile"})
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	defer close(release)

	profiles := profile.NewRegistry(
		"cluster",
		[]agents.ModelProfile{{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, MaxSteps: 1, MaxOutputTokens: 1}},
	)
	worker := &Executor{
		Jobs:            testJobs(),
		MCPURL:          "http://mcp/mcp",
		Secret:          "secret",
		WorkerID:        "agent",
		Profiles:        profiles,
		DecisionTimeout: time.Second,
		Concurrency:     4,
		Client:          client,
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
			return runnerFunc(func(ctx context.Context, _ agents.Session) (agents.Result, error) {
				started <- struct{}{}
				select {
				case <-release:
				case <-ctx.Done():
				}
				return agents.Result{Accepted: true}, nil
			}), nil
		},
	}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	for range 4 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("four runners did not start concurrently")
		}
	}
	time.Sleep(10 * time.Millisecond)
	if claims.Load() != 4 {
		t.Fatalf("claimed %d jobs for four execution slots", claims.Load())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWorkerClaimAndReportingFailures(t *testing.T) {
	clientFor := func(status int, body string, transportErr error) *http.Client {
		return &http.Client{Transport: agentRoundTrip(func(*http.Request) (*http.Response, error) {
			if transportErr != nil {
				return nil, transportErr
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
		})}
	}
	worker := &Executor{Jobs: testJobs(), MCPURL: "http://mcp/mcp", Secret: "secret", WorkerID: "agent", DecisionTimeout: time.Second}
	worker.Client = clientFor(http.StatusInternalServerError, "", nil)
	if _, _, err := worker.claim(context.Background(), []string{"profile"}); err == nil {
		t.Fatal("claim status accepted")
	}
	worker.Client = clientFor(http.StatusOK, "not-json", nil)
	if _, _, err := worker.claim(context.Background(), []string{"profile"}); err == nil {
		t.Fatal("bad claim accepted")
	}
	worker.Client = clientFor(http.StatusOK, `{"requestId":"request","question":7}`, nil)
	if _, _, err := worker.claim(context.Background(), []string{"profile"}); err == nil {
		t.Fatal("claim that its job type cannot read accepted")
	}
	worker.Client = clientFor(http.StatusOK, `{"requestId":"request","jobType":"write","question":"What?"}`, nil)
	if claimed, ok, err := worker.claim(context.Background(), []string{"profile"}); err != nil || !ok || claimed.task.SystemPrompt != "write: What?" {
		t.Fatalf("claimed=%+v ok=%t err=%v", claimed, ok, err)
	}
	want := errors.New("network")
	worker.Client = clientFor(0, "", want)
	if _, _, err := worker.claim(context.Background(), []string{"profile"}); !errors.Is(err, want) {
		t.Fatal(err)
	}
	worker.Client = clientFor(http.StatusInternalServerError, "", nil)
	if err := worker.fail(context.Background(), "request", "provider", agents.Result{}); err == nil {
		t.Fatal("fail status accepted")
	}
	if err := worker.reportUsage(context.Background(), "request", agents.Result{}); err == nil {
		t.Fatal("usage status accepted")
	}
}

func TestRunJobReportsUnavailableAndRunnerFailures(t *testing.T) {
	var failures atomic.Int32
	var reportedOutcome string
	var logs bytes.Buffer
	client := &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/fail") {
			failures.Add(1)
			var payload struct {
				Metadata map[string]any `json:"metadata"`
			}
			_ = json.NewDecoder(request.Body).Decode(&payload)
			if outcome, ok := payload.Metadata["runnerOutcome"].(string); ok {
				reportedOutcome = outcome
			}
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}
	profiles := profile.NewRegistry(
		"cluster",
		[]agents.ModelProfile{{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, MaxSteps: 1, MaxOutputTokens: 1}},
	)
	worker := &Executor{
		Jobs:            testJobs(),
		MCPURL:          "http://mcp/mcp",
		Secret:          "secret",
		Profiles:        profiles,
		DecisionTimeout: time.Second,
		Client:          client,
		Logger:          slog.New(slog.NewJSONHandler(&logs, nil)),
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
			return fakeRunner{err: errors.New("provider said 429\nwith Bearer secret-value")}, nil
		},
	}
	worker.runJob(context.Background(), job{CapabilityToken: "server-issued-capability", RequestID: "request", ProfileID: "missing"})
	worker.runJob(context.Background(), job{CapabilityToken: "server-issued-capability", RequestID: "request", ProfileID: "profile"})
	worker.RunnerFactory = func(agents.ModelProfile) (agents.Runner, error) { return nil, errors.New("factory") }
	worker.runJob(context.Background(), job{CapabilityToken: "server-issued-capability", RequestID: "request", ProfileID: "profile"})
	if failures.Load() != 3 {
		t.Fatalf("failures=%d", failures.Load())
	}
	if reportedOutcome != "execution_error" || !strings.Contains(logs.String(), `"msg":"decision_runner_failed"`) || !strings.Contains(logs.String(), `"runner_outcome":"execution_error"`) {
		t.Fatalf("outcome=%q logs=%s", reportedOutcome, logs.String())
	}
	if !strings.Contains(logs.String(), `"error":"provider said 429 with Bearer [redacted]"`) || strings.Contains(logs.String(), "secret-value") {
		t.Fatalf("runner error detail missing or unredacted: %s", logs.String())
	}
}

func TestShutdownStillReportsInterruptedDecisions(t *testing.T) {
	for _, test := range []struct {
		name   string
		result agents.Result
		err    error
		path   string
	}{
		{name: "interrupted run", err: context.Canceled, path: "/internal/agent/fail"},
		{name: "accepted plan", result: agents.Result{Accepted: true, Usage: agents.Usage{Requests: 1}}, path: "/internal/agent/usage"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reported []string
			client := &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
				if err := request.Context().Err(); err != nil {
					return nil, err
				}
				reported = append(reported, request.URL.Path)
				return agentResponse(http.StatusNoContent, ""), nil
			})}
			profiles := profile.NewRegistry(
				"cluster",
				[]agents.ModelProfile{{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, MaxSteps: 1, MaxOutputTokens: 1}},
			)
			worker := &Executor{
				Jobs:            testJobs(),
				MCPURL:          "http://mcp/mcp",
				Secret:          "secret",
				Profiles:        profiles,
				DecisionTimeout: time.Second,
				Client:          client,
				Logger:          slog.New(slog.DiscardHandler),
				RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
					return fakeRunner{result: test.result, err: test.err}, nil
				},
			}
			shutdown, stop := context.WithCancel(context.Background())
			stop()
			worker.runJob(shutdown, job{CapabilityToken: "server-issued-capability", RequestID: "request", ProfileID: "profile"})
			if !reflect.DeepEqual(reported, []string{test.path}) {
				t.Fatalf("reports after shutdown = %v, want %s", reported, test.path)
			}
		})
	}
}

func TestRunnerFailureLogRedactsNetworkIdentity(t *testing.T) {
	var logs bytes.Buffer
	refused := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.0.0.5"), Port: 18084}, Err: errors.New("connect: connection refused")}
	lookup := &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "battlefield-ai-gateway.internal"}}
	run := jobRun{logger: slog.New(slog.NewJSONHandler(&logs, nil)), started: time.Now()}
	run.logFailure(context.Background(), "mcp_context", "execution_error", fmt.Errorf("prefetch: %w", errors.Join(refused, lookup)))
	if strings.Contains(logs.String(), "10.0.0.5") || strings.Contains(logs.String(), "battlefield-ai-gateway.internal") ||
		!strings.Contains(logs.String(), "dial tcp: connect: connection refused") || !strings.Contains(logs.String(), "dial tcp: lookup failed: no such host") {
		t.Fatalf("network identity leaked or cause lost: %s", logs.String())
	}
}

func TestCompletionWithoutPlanFailsImmediately(t *testing.T) {
	var failed bool
	var logs bytes.Buffer
	w := &Executor{MCPURL: "http://mcp/mcp", Client: &http.Client{Transport: agentRoundTrip(func(r *http.Request) (*http.Response, error) {
		status := http.StatusConflict
		if strings.HasSuffix(r.URL.Path, "/fail") {
			var body struct {
				Category string
				Usage    agents.Usage
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body.Category != "plan_not_submitted" || body.Usage.Requests != 1 {
				t.Fatal("failure lost reason or usage")
			}
			failed = true
			status = http.StatusNoContent
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})}}
	ctx := context.Background()
	w.finishJob(ctx, ctx, jobRun{logger: slog.New(slog.NewJSONHandler(&logs, nil)), started: time.Now(), requestID: "request"}, agents.Result{Accepted: true, Usage: agents.Usage{Requests: 1}}, nil)
	if !failed || strings.Contains(logs.String(), "decision_runner_completed") {
		t.Fatal("false success was not converted to failure")
	}
}

func TestUsageRetriesTransientEOF(t *testing.T) {
	attempts := 0
	w := &Executor{MCPURL: "http://mcp/mcp", Client: &http.Client{Transport: agentRoundTrip(func(r *http.Request) (*http.Response, error) {
		attempts++
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal("retry lost request body")
		}
		if attempts == 1 {
			return nil, io.EOF
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}}
	if err := w.reportUsage(context.Background(), "request", agents.Result{}); err != nil || attempts != 2 {
		t.Fatalf("retry failed %d %v", attempts, err)
	}
}

func TestTransientClaimFailureDoesNotCancelSibling(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan context.Context, 1)
	retried := make(chan struct{})
	var claims atomic.Int32
	client := &http.Client{Transport: agentRoundTrip(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Path, "/claim") {
			return agentResponse(http.StatusNoContent, ""), nil
		}
		switch claims.Add(1) {
		case 1:
			b, _ := json.Marshal(job{CapabilityToken: "capability", RequestID: "one", ProfileID: "profile"})
			return agentResponse(200, string(b)), nil
		case 2:
			return agentResponse(503, ""), nil
		default:
			select {
			case <-retried:
			default:
				close(retried)
			}
			<-req.Context().Done()
			return nil, req.Context().Err()
		}
	})}
	profiles := profile.NewRegistry(
		"cluster",
		[]agents.ModelProfile{{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, MaxSteps: 1, MaxOutputTokens: 1}},
	)
	w := &Executor{
		Jobs:            testJobs(),
		MCPURL:          "http://mcp/mcp",
		Profiles:        profiles,
		Concurrency:     2,
		Client:          client,
		PollInterval:    time.Millisecond,
		DecisionTimeout: time.Minute,
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
			return runnerFunc(func(ctx context.Context, _ agents.Session) (agents.Result, error) {
				started <- ctx
				<-ctx.Done()
				return agents.Result{}, ctx.Err()
			}), nil
		},
	}
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	var running context.Context
	select {
	case running = <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not start")
	}
	select {
	case <-retried:
	case <-time.After(2 * time.Second):
		t.Fatal("claim not retried")
	}
	if running.Err() != nil {
		t.Fatal("transient claim cancelled sibling")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("worker failed to stop")
	}
}

func TestServiceURLDerivesControlAndGenerationEndpoints(t *testing.T) {
	for _, mcpURL := range []string{"http://mcp:8084/mcp", "http://mcp:8084/mcp/", "http://mcp:8084", "http://mcp:8084/"} {
		w := &Executor{MCPURL: mcpURL}
		if got := w.serviceURL("/internal/agent/claim"); got != "http://mcp:8084/internal/agent/claim" {
			t.Errorf("serviceURL(%q) = %q", mcpURL, got)
		}
		if got := w.serviceURL("/generation-mcp"); got != "http://mcp:8084/generation-mcp" {
			t.Errorf("generation URL for %q = %q", mcpURL, got)
		}
	}
}

// signallingRunner reports each start on started, then waits for finish. Both waits
// honor cancellation: after Resume, finished jobs are re-claimed until the test cancels,
// and a blocking send on a full started channel would never see that cancellation.
func signallingRunner(started chan<- struct{}, finish <-chan struct{}) agents.Runner {
	return runnerFunc(func(ctx context.Context, _ agents.Session) (agents.Result, error) {
		select {
		case started <- struct{}{}:
		case <-ctx.Done():
			return agents.Result{}, ctx.Err()
		}
		select {
		case <-finish:
			return agents.Result{Accepted: true}, nil
		case <-ctx.Done():
			return agents.Result{}, ctx.Err()
		}
	})
}

func TestDrainStopsNewClaimsAndLetsRunningDecisionsFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var claims atomic.Int32
	client := &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/claim") {
			id := claims.Add(1)
			body, _ := json.Marshal(job{CapabilityToken: "server-issued-capability", RequestID: fmt.Sprintf("request-%d", id), ProfileID: "profile"})
			return agentResponse(http.StatusOK, string(body)), nil
		}
		return agentResponse(http.StatusNoContent, ""), nil
	})}
	started := make(chan struct{}, 4)
	finish := make(chan struct{})
	profiles := profile.NewRegistry(
		"cluster",
		[]agents.ModelProfile{{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, MaxSteps: 1, MaxOutputTokens: 1}},
	)
	worker := &Executor{
		Jobs:            testJobs(),
		MCPURL:          "http://mcp/mcp",
		Secret:          "secret",
		WorkerID:        "agent",
		Profiles:        profiles,
		PollInterval:    time.Millisecond,
		DecisionTimeout: time.Second,
		Concurrency:     1,
		Client:          client,
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
			return signallingRunner(started, finish), nil
		},
	}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	<-started
	worker.Drain()
	if status := worker.Status(); !status.Draining || status.Active != 1 || status.Concurrency != 1 {
		t.Fatalf("status while draining a running decision = %+v", status)
	}
	close(finish)
	deadline := time.Now().Add(2 * time.Second)
	for worker.Status().Active != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the running decision did not finish after drain")
		}
		time.Sleep(time.Millisecond)
	}
	claimed := claims.Load()
	time.Sleep(20 * time.Millisecond)
	if claims.Load() != claimed {
		t.Fatal("a draining worker claimed new work")
	}
	worker.Resume()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("a resumed worker did not claim again")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestWorkerExecutesFrozenSelectionOrFailsUnavailable(t *testing.T) {
	t.Setenv("SELECTION_CLI_AVAILABLE", "true")
	profiles := profile.NewCatalog(
		"cluster",
		[]agents.ModelProfile{
			{
				ID:                              "cli",
				DisplayName:                     "CLI",
				Provider:                        "codex-cli",
				Runtime:                         "cli",
				Scope:                           "local",
				Enabled:                         true,
				Model:                           "fast",
				SupportedVersionPrefix:          "codex-cli 0.155.",
				AvailabilityEnvironmentVariable: "SELECTION_CLI_AVAILABLE",
				ModelOptions:                    []agents.ModelOption{{ID: "deep", Aliases: []string{"deep-alias"}, ReasoningEfforts: []string{"low"}}},
			},
		},
	)
	// A selection frozen under an alias the option replaced runs the option's ID.
	for _, test := range []struct {
		model      string
		invoked    bool
		reportPath string
	}{{"deep", true, "/internal/agent/usage"}, {"deep-alias", true, "/internal/agent/usage"}, {"removed", false, "/internal/agent/fail"}} {
		invoked := false
		reportPath := ""
		worker := &Executor{Profiles: profiles, DecisionTimeout: time.Second, MCPURL: "http://mcp/mcp", Client: &http.Client{Transport: agentRoundTrip(func(req *http.Request) (*http.Response, error) {
			reportPath = req.URL.Path
			return agentResponse(204, ""), nil
		})}, RunnerFactory: func(p agents.ModelProfile) (agents.Runner, error) {
			invoked = true
			if p.Model != "deep" || p.ReasoningEffort != "low" {
				t.Fatalf("wrong selection: %+v", p)
			}
			return runnerFunc(func(_ context.Context, s agents.Session) (agents.Result, error) {
				if s.Profile.Model != "deep" {
					t.Fatal("wrong session model")
				}
				return agents.Result{Accepted: true}, nil
			}), nil
		}}
		claimed := time.Now()
		worker.runJob(
			context.Background(),
			job{RequestID: "request", ProfileID: "cli", CapabilityToken: "scoped", ModelIdentifier: test.model, ReasoningEffort: "low", CreatedAt: claimed.Add(-time.Second), ClaimedAt: &claimed},
		)
		if test.invoked != invoked {
			t.Fatal("unexpected execution", test.model, invoked)
		}
		if reportPath != test.reportPath {
			t.Fatal(reportPath)
		}
	}
}

// A decision runs the model it froze, or the profile default when it froze none. One whose
// model left the profile fails instead of running another model.
func TestAPIWorkerExecutesFrozenModelOption(t *testing.T) {
	profiles := profile.NewRegistry(
		"cluster",
		[]agents.ModelProfile{
			{
				ID:           "api",
				DisplayName:  "API",
				Provider:     "openai",
				Runtime:      "api",
				Scope:        "cluster",
				Enabled:      true,
				Model:        "default",
				ModelOptions: []agents.ModelOption{{ID: "default"}, {ID: "deep", ReasoningEfforts: []string{"high"}}},
			},
		},
	)
	for _, test := range []struct {
		model, effort, wantModel, reportPath string
	}{
		{"deep", "high", "deep", "/internal/agent/usage"},
		{"deep", "", "deep", "/internal/agent/usage"},
		{"", "", "default", "/internal/agent/usage"},
		{"removed", "", "", "/internal/agent/fail"},
		{"removed", "high", "", "/internal/agent/fail"},
	} {
		invoked, reportPath := false, ""
		worker := &Executor{Profiles: profiles, DecisionTimeout: time.Second, MCPURL: "http://mcp/mcp", Client: &http.Client{Transport: agentRoundTrip(func(req *http.Request) (*http.Response, error) {
			reportPath = req.URL.Path
			return agentResponse(204, ""), nil
		})}, RunnerFactory: func(p agents.ModelProfile) (agents.Runner, error) {
			invoked = true
			if p.Model != test.wantModel || p.ReasoningEffort != test.effort {
				t.Fatalf("%+v: wrong selection %+v", test, p)
			}
			return fakeRunner{result: agents.Result{Accepted: true}}, nil
		}}
		worker.runJob(context.Background(), job{RequestID: "request", ProfileID: "api", CapabilityToken: "scoped", ModelIdentifier: test.model, ReasoningEffort: test.effort})
		if invoked != (test.reportPath == "/internal/agent/usage") || reportPath != test.reportPath {
			t.Fatalf("%+v: invoked = %t, report = %q", test, invoked, reportPath)
		}
	}
}

func TestStatusReportsServedAndUnavailableProfiles(t *testing.T) {
	profiles := profile.NewRegistry("cluster", []agents.ModelProfile{
		{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, MaxSteps: 1, MaxOutputTokens: 1},
		{ID: "off", DisplayName: "Off", Provider: "openai", Runtime: "api", Scope: "cluster", MaxSteps: 1, MaxOutputTokens: 1},
	})
	status := (&Executor{Profiles: profiles, Concurrency: 2}).Status()
	if !reflect.DeepEqual(status.Profiles, []string{"profile"}) || len(status.Unavailable) != 1 || status.Unavailable["off"] != "disabled by configuration" {
		t.Fatalf("status = %+v", status)
	}
	if empty := (&Executor{Concurrency: 1}).Status(); empty.Profiles == nil || len(empty.Profiles) != 0 || empty.Unavailable != nil {
		t.Fatalf("status without a registry = %+v", empty)
	}
}
