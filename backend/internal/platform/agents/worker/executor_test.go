// Checks how the worker claims tasks: what it asks for, its concurrency limit, failed claims
// and draining.

package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/profile"
)

// testTaskTypes builds each task from the claim's input, which only the task type can read.
func testTaskTypes() TaskTypes {
	task := func(kind string) func(agents.Claim) (agents.Task, error) {
		return func(claim agents.Claim) (agents.Task, error) {
			var input struct{ Question string }
			err := json.Unmarshal(claim.Input, &input)
			return agents.Task{SystemPrompt: kind + ": " + input.Question}, err
		}
	}
	return TaskTypes{"answer": task("answer"), "write": task("write")}
}

func testProfiles() *profile.Registry {
	return profile.NewRegistry("cluster", []agents.ModelProfile{
		{ID: "profile", DisplayName: "Profile", Provider: "openai", Runtime: "api", Scope: "cluster", Model: "model-x", Enabled: true, MaxSteps: 12, MaxOutputTokens: 4000},
	})
}

func testClaim(requestID string) agents.Claim {
	return agents.Claim{
		RequestID: requestID, TaskType: "answer", CapabilityToken: "server-issued-capability", ExecutionDeadline: time.Now().Add(time.Minute),
		ProfileID: "profile", Input: json.RawMessage(`{"question":"Why?"}`),
	}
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

func agentResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func (r fakeRunner) Run(context.Context, agents.Session) (agents.Result, error) {
	return r.result, r.err
}

func TestWorkerClaimsRunsAndReports(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var claims, reports atomic.Int32
	client := &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("%s without the worker secret", request.URL.Path)
		}
		if request.URL.Path == "/internal/agent/finish" {
			reports.Add(1)
			cancel()
			return agentResponse(http.StatusOK, `{"accepted":true}`), nil
		}
		var asked agents.ClaimRequest
		want := agents.ClaimRequest{ProtocolVersion: agents.ProtocolVersion, WorkerID: "agent", TaskTypes: []string{"answer", "write"}, ProfileIDs: []string{"profile"}, WaitSeconds: 5}
		if err := json.NewDecoder(request.Body).Decode(&asked); err != nil || request.URL.Path != "/internal/agent/claim" || !reflect.DeepEqual(asked, want) {
			t.Errorf("%s asked for %+v (%v), want %+v", request.URL.Path, asked, err, want)
		}
		if claims.Add(1) != 1 {
			return agentResponse(http.StatusNoContent, ""), nil
		}
		body, _ := json.Marshal(testClaim("request"))
		return agentResponse(http.StatusOK, string(body)), nil
	})}
	worker := &Executor{
		TaskTypes: testTaskTypes(), MCPURL: "http://mcp/mcp", Secret: "secret", WorkerID: "agent", Profiles: testProfiles(), PollInterval: time.Millisecond, Concurrency: 2, Client: client,
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
			return runnerFunc(func(_ context.Context, session agents.Session) (agents.Result, error) {
				if session.RequestID != "request" || session.CapabilityToken != "server-issued-capability" || session.Task.SystemPrompt != "answer: Why?" || session.MCPURL != "http://mcp/mcp" {
					t.Errorf("session = %+v", session)
				}
				return agents.Result{Accepted: true}, nil
			}), nil
		},
	}
	if err := worker.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if reports.Load() != 1 {
		t.Fatalf("%d reports", reports.Load())
	}
}

func TestWorkerNeedsItsSettings(t *testing.T) {
	for want, worker := range map[string]*Executor{
		"concurrency": {TaskTypes: testTaskTypes()},
		"task types":  {Concurrency: 1},
		"registry":    {Concurrency: 1, TaskTypes: testTaskTypes()},
	} {
		if err := worker.Run(context.Background()); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("worker without %s: %v", want, err)
		}
	}
}

func TestWorkerDoesNotClaimBeyondAvailableConcurrency(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var claims atomic.Int32
	client := &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/claim") {
			id := claims.Add(1)
			body, _ := json.Marshal(testClaim(fmt.Sprintf("request-%d", id)))
			return agentResponse(http.StatusOK, string(body)), nil
		}
		return agentResponse(http.StatusOK, `{"accepted":true}`), nil
	})}
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	defer close(release)

	worker := &Executor{
		TaskTypes:   testTaskTypes(),
		MCPURL:      "http://mcp/mcp",
		Secret:      "secret",
		WorkerID:    "agent",
		Profiles:    testProfiles(),
		Concurrency: 4,
		Client:      client,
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
		t.Fatalf("claimed %d tasks for four execution slots", claims.Load())
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A gateway that is away for a moment is asked again. One that refuses this worker, for example
// because it needs an upgrade, stops it.
func TestClaimFailures(t *testing.T) {
	network := errors.New("network")
	for name, tc := range map[string]struct {
		status    int
		body      string
		transport error
		transient bool
	}{
		"gateway error":  {status: http.StatusInternalServerError, transient: true},
		"too many calls": {status: http.StatusTooManyRequests, transient: true},
		"network":        {transport: network, transient: true},
		"refused":        {status: http.StatusConflict},
		"not a claim":    {status: http.StatusOK, body: "not-json"},
	} {
		client := &http.Client{Transport: agentRoundTrip(func(*http.Request) (*http.Response, error) {
			if tc.transport != nil {
				return nil, tc.transport
			}
			return agentResponse(tc.status, tc.body), nil
		})}
		worker := &Executor{TaskTypes: testTaskTypes(), MCPURL: "http://mcp/mcp", PollInterval: time.Millisecond, Logger: slog.New(slog.DiscardHandler), Client: client}
		_, ok, err := worker.claim(context.Background(), []string{"profile"})
		if ok || err == nil || errors.Is(err, errTransientClaim) != tc.transient || (tc.transport != nil && !errors.Is(err, tc.transport)) {
			t.Errorf("%s: claimed %t, %v", name, ok, err)
		}
		if stopped := worker.claimAndRun(context.Background(), []string{"profile"}) != nil; stopped == tc.transient {
			t.Errorf("%s: worker stopped: %t", name, stopped)
		}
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
			return agentResponse(http.StatusOK, `{"accepted":true}`), nil
		}
		switch claims.Add(1) {
		case 1:
			b, _ := json.Marshal(testClaim("one"))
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
	w := &Executor{
		TaskTypes:    testTaskTypes(),
		MCPURL:       "http://mcp/mcp",
		Profiles:     testProfiles(),
		Concurrency:  2,
		Client:       client,
		PollInterval: time.Millisecond,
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

func TestServiceURLDerivesTheDispatchAddress(t *testing.T) {
	for _, mcpURL := range []string{"http://mcp:8084/mcp", "http://mcp:8084/mcp/", "http://mcp:8084", "http://mcp:8084/"} {
		w := &Executor{MCPURL: mcpURL}
		if got := w.serviceURL("/internal/agent/claim"); got != "http://mcp:8084/internal/agent/claim" {
			t.Errorf("serviceURL(%q) = %q", mcpURL, got)
		}
	}
}

// signallingRunner reports each start on started, then waits for finish. Both waits
// honor cancellation: after Resume, finished tasks are re-claimed until the test cancels,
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

func TestDrainStopsNewClaimsAndLetsRunningTasksFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var claims atomic.Int32
	client := &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
		if strings.HasSuffix(request.URL.Path, "/claim") {
			id := claims.Add(1)
			body, _ := json.Marshal(testClaim(fmt.Sprintf("request-%d", id)))
			return agentResponse(http.StatusOK, string(body)), nil
		}
		return agentResponse(http.StatusOK, `{"accepted":true}`), nil
	})}
	started := make(chan struct{}, 4)
	finish := make(chan struct{})
	worker := &Executor{
		TaskTypes:    testTaskTypes(),
		MCPURL:       "http://mcp/mcp",
		Secret:       "secret",
		WorkerID:     "agent",
		Profiles:     testProfiles(),
		PollInterval: time.Millisecond,
		Concurrency:  1,
		Client:       client,
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) {
			return signallingRunner(started, finish), nil
		},
	}
	done := make(chan error, 1)
	go func() { done <- worker.Run(ctx) }()
	<-started
	worker.Drain()
	if status := worker.Status(); !status.Draining || status.Active != 1 || status.Concurrency != 1 {
		t.Fatalf("status while draining a running task = %+v", status)
	}
	close(finish)
	deadline := time.Now().Add(2 * time.Second)
	for worker.Status().Active != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the running task did not finish after drain")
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
