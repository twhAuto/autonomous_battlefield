// Checks one run of a claimed task: what the model gets, which model runs, the deadline, and
// what is reported.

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
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/profile"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
)

// testRun is a worker whose reports are recorded instead of sent.
type testRun struct {
	*Executor
	reports []agents.FinishRequest
	logs    bytes.Buffer
}

// newTestRun returns a worker that uses the runner and gets the gateway's answer to its report.
func newTestRun(t *testing.T, taskRunner agents.Runner, answer string) *testRun {
	run := &testRun{}
	run.Executor = &Executor{
		TaskTypes: testTaskTypes(), MCPURL: "http://mcp/mcp", Secret: "secret", Profiles: testProfiles(), Logger: slog.New(slog.NewJSONHandler(&run.logs, nil)),
		RunnerFactory: func(agents.ModelProfile) (agents.Runner, error) { return taskRunner, nil },
		Client: &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
			if err := request.Context().Err(); err != nil {
				return nil, err
			}
			var report agents.FinishRequest
			if err := json.NewDecoder(request.Body).Decode(&report); err != nil || request.URL.Path != "/internal/agent/finish" || request.Header.Get("Authorization") != "Bearer secret" {
				t.Errorf("report to %s: %v", request.URL.Path, err)
			}
			run.reports = append(run.reports, report)
			return agentResponse(http.StatusOK, answer), nil
		})},
	}
	return run
}

// report returns the only report of the run.
func (run *testRun) report(t *testing.T) agents.FinishRequest {
	t.Helper()
	if len(run.reports) != 1 {
		t.Fatalf("%d reports: %+v", len(run.reports), run.reports)
	}
	return run.reports[0]
}

const accepted = `{"accepted":true}`

func TestRunReportsWhatTheModelUsed(t *testing.T) {
	run := newTestRun(t, fakeRunner{result: agents.Result{Accepted: true, Usage: agents.Usage{Requests: 2}}}, accepted)
	run.runTask(context.Background(), testClaim("request"))
	report := run.report(t)
	if report.RequestID != "request" || report.TaskType != "answer" || report.Category != "" || report.Model != "model-x" || report.Usage.Requests != 2 || report.Metadata["runnerDurationMs"] == nil {
		t.Fatalf("report %+v", report)
	}
	if !strings.Contains(run.logs.String(), `"msg":"agent_task_completed"`) || strings.Contains(run.logs.String(), "agent_task_failed") {
		t.Fatalf("logs %s", run.logs.String())
	}
}

func TestRunReportsWhyATaskCouldNotRun(t *testing.T) {
	ran := runnerFunc(func(context.Context, agents.Session) (agents.Result, error) {
		t.Error("the task ran")
		return agents.Result{}, nil
	})
	for want, change := range map[string]func(*Executor, *agents.Claim){
		"unsupported_task":            func(_ *Executor, claim *agents.Claim) { claim.TaskType = "shell" },
		"capability":                  func(_ *Executor, claim *agents.Claim) { claim.CapabilityToken = "" },
		"profile_unavailable":         func(_ *Executor, claim *agents.Claim) { claim.ProfileID = "missing" },
		"model_selection_unavailable": func(_ *Executor, claim *agents.Claim) { claim.ModelIdentifier = "removed" },
		"provider_unavailable": func(e *Executor, _ *agents.Claim) {
			e.RunnerFactory = func(agents.ModelProfile) (agents.Runner, error) { return nil, errors.New("factory") }
		},
	} {
		run, claim := newTestRun(t, ran, `{"accepted":false,"errorCategory":"`+want+`"}`), testClaim("request")
		change(run.Executor, &claim)
		run.runTask(context.Background(), claim)
		if report := run.report(t); report.Category != want || report.Metadata["runnerOutcome"] != "not_started" {
			t.Errorf("%s: report %+v", want, report)
		}
	}
	run, claim := newTestRun(t, ran, accepted), testClaim("request")
	claim.Input = json.RawMessage(`{"question":7}`)
	run.runTask(context.Background(), claim)
	if report := run.report(t); report.Category != "unsupported_task" {
		t.Errorf("unreadable input: report %+v", report)
	}
}

func TestRunReportsAndLogsRunnerFailures(t *testing.T) {
	run := newTestRun(t, fakeRunner{err: errors.New("provider said 429\nwith Bearer secret-value")}, `{"accepted":false,"errorCategory":"runner"}`)
	run.runTask(context.Background(), testClaim("request"))
	if report := run.report(t); report.Category != "runner" || report.Metadata["runnerOutcome"] != "execution_error" {
		t.Fatalf("report %+v", report)
	}
	for _, expected := range []string{`"msg":"agent_task_failed"`, `"runner_outcome":"execution_error"`, `"error":"provider said 429 with Bearer [redacted]"`} {
		if !strings.Contains(run.logs.String(), expected) {
			t.Errorf("logs lack %s: %s", expected, run.logs.String())
		}
	}
	if strings.Contains(run.logs.String(), "secret-value") {
		t.Fatal("the runner's error was logged unredacted")
	}
	named := newTestRun(t, fakeRunner{result: agents.Result{ErrorCategory: "invalid_output", Usage: agents.Usage{Requests: 1}}, err: errors.New("invalid")}, `{"accepted":false}`)
	named.runTask(context.Background(), testClaim("request"))
	if report := named.report(t); report.Category != "invalid_output" || report.Usage.Requests != 1 {
		t.Fatalf("report %+v", report)
	}
}

func TestRunnerFailureLogRedactsNetworkIdentity(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.0.0.5"), Port: 18084}, Err: errors.New("connect: connection refused")}
	lookup := &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "battlefield-ai-gateway.internal"}}
	run := newTestRun(t, fakeRunner{err: fmt.Errorf("prefetch: %w", errors.Join(refused, lookup))}, `{"accepted":false}`)
	run.runTask(context.Background(), testClaim("request"))
	logs := run.logs.String()
	if strings.Contains(logs, "10.0.0.5") || strings.Contains(logs, "battlefield-ai-gateway.internal") ||
		!strings.Contains(logs, "dial tcp: connect: connection refused") || !strings.Contains(logs, "dial tcp: lookup failed: no such host") {
		t.Fatalf("network identity leaked or cause lost: %s", logs)
	}
}

// Only the gateway knows whether an answer was stored, so its word ends the run.
func TestRunWithoutAStoredAnswerIsAFailure(t *testing.T) {
	run := newTestRun(t, fakeRunner{result: agents.Result{Accepted: true, Usage: agents.Usage{Requests: 1}}}, `{"accepted":false,"errorCategory":"no_submission"}`)
	run.runTask(context.Background(), testClaim("request"))
	if report := run.report(t); report.Category != "" || report.Usage.Requests != 1 {
		t.Fatalf("report %+v", report)
	}
	if logs := run.logs.String(); strings.Contains(logs, "agent_task_completed") || !strings.Contains(logs, `"error_category":"no_submission","runner_outcome":"not_accepted"`) {
		t.Fatalf("a false success was logged: %s", logs)
	}
}

// A CLI can crash after the model submitted its answer. The answer still counts, and the
// report and the log keep the crash.
func TestFailureAfterAStoredAnswerIsASuccess(t *testing.T) {
	run := newTestRun(t, fakeRunner{err: errors.New("exit status 1")}, accepted)
	run.runTask(context.Background(), testClaim("request"))
	if report := run.report(t); report.Category != "runner" || report.Metadata["runnerOutcome"] != "execution_error" {
		t.Fatalf("report %+v", report)
	}
	logs := run.logs.String()
	if strings.Contains(logs, "agent_task_failed") || !strings.Contains(logs, `"msg":"agent_task_completed"`) || !strings.Contains(logs, `"error":"exit status 1"`) {
		t.Fatalf("logs %s", logs)
	}
}

// Without the gateway's word, a failed run is logged as a failure beside the lost report.
func TestFailedRunIsLoggedWhenItsReportIsLost(t *testing.T) {
	run := newTestRun(t, fakeRunner{err: errors.New("exit status 1")}, accepted)
	run.Client = &http.Client{Transport: agentRoundTrip(func(*http.Request) (*http.Response, error) { return agentResponse(http.StatusNotFound, ""), nil })}
	run.runTask(context.Background(), testClaim("request"))
	for _, expected := range []string{`"msg":"agent_task_failed"`, `"msg":"agent_task_report_failed"`} {
		if !strings.Contains(run.logs.String(), expected) {
			t.Errorf("logs lack %s: %s", expected, run.logs.String())
		}
	}
}

func TestShutdownStillReportsInterruptedRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		runner            fakeRunner
		category, outcome string
	}{
		"interrupted run": {fakeRunner{err: context.Canceled}, "runner", "canceled"},
		"accepted answer": {fakeRunner{result: agents.Result{Accepted: true}}, "", ""},
	} {
		run := newTestRun(t, tc.runner, accepted)
		shutdown, stop := context.WithCancel(context.Background())
		stop()
		run.runTask(shutdown, testClaim("request"))
		outcome, _ := run.report(t).Metadata["runnerOutcome"].(string)
		if run.reports[0].Category != tc.category || outcome != tc.outcome {
			t.Errorf("%s: report %+v", name, run.reports[0])
		}
	}
}

// The database sets the deadline, so a claim that arrives late cannot run longer than its slot.
func TestRunEndsAtTheClaimsDeadline(t *testing.T) {
	var deadline time.Time
	run := newTestRun(t, runnerFunc(func(ctx context.Context, _ agents.Session) (agents.Result, error) {
		deadline, _ = ctx.Deadline()
		<-ctx.Done()
		return agents.Result{}, ctx.Err()
	}), `{"accepted":false,"errorCategory":"timeout"}`)
	for _, expiry := range []time.Time{{}, time.Now().Add(-time.Second), time.Now().Add(20 * time.Millisecond)} {
		claim := testClaim("request")
		claim.ExecutionDeadline = expiry
		run.reports = nil
		run.runTask(context.Background(), claim)
		if report := run.report(t); !deadline.Equal(expiry) || report.Metadata["runnerOutcome"] != "deadline_exceeded" {
			t.Errorf("deadline %s, want %s; report %+v", deadline, expiry, report)
		}
	}
}

func TestReportIsRepeatedAfterAPassingFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		answers  []int // 0 is a lost connection
		attempts int
		reported bool
	}{
		"lost connection": {[]int{0, http.StatusOK}, 2, true},
		"gateway error":   {[]int{http.StatusInternalServerError, 0, http.StatusOK}, 3, true},
		"stays away":      {[]int{0, 0, 0, http.StatusOK}, 3, false},
		"refused":         {[]int{http.StatusNotFound, http.StatusOK}, 1, false},
	} {
		run, attempts := newTestRun(t, fakeRunner{result: agents.Result{Accepted: true}}, accepted), 0
		run.Client = &http.Client{Transport: agentRoundTrip(func(request *http.Request) (*http.Response, error) {
			var report agents.FinishRequest
			if err := json.NewDecoder(request.Body).Decode(&report); err != nil || report.RequestID != "request" {
				t.Errorf("%s: a repeated report lost its body: %v", name, err)
			}
			attempts++
			if status := tc.answers[attempts-1]; status != 0 {
				return agentResponse(status, accepted), nil
			}
			return nil, io.EOF
		})}
		run.runTask(context.Background(), testClaim("request"))
		completed, unreported := strings.Contains(run.logs.String(), "agent_task_completed"), strings.Contains(run.logs.String(), "agent_task_report_failed")
		if attempts != tc.attempts || completed != tc.reported || unreported == tc.reported {
			t.Errorf("%s: %d attempts, logs %s", name, attempts, run.logs.String())
		}
	}
}

// A task runs the model it froze, or the profile's own when it froze none. One whose model left
// the profile fails instead of running another model.
func TestRunUsesTheFrozenModel(t *testing.T) {
	t.Setenv("SELECTION_CLI_AVAILABLE", "true")
	profiles := profile.NewCatalog("cluster", []agents.ModelProfile{
		{
			ID: "cli", DisplayName: "CLI", Provider: "codex-cli", Runtime: "cli", Scope: "local", Enabled: true, Model: "fast",
			SupportedVersionPrefix: "codex-cli 0.155.", AvailabilityEnvironmentVariable: "SELECTION_CLI_AVAILABLE",
			ModelOptions: []agents.ModelOption{{ID: "deep", Aliases: []string{"deep-alias"}, ReasoningEfforts: []string{"low"}}},
		},
		{
			ID: "api", DisplayName: "API", Provider: "openai", Runtime: "api", Scope: "cluster", Enabled: true, Model: "default",
			ModelOptions: []agents.ModelOption{{ID: "default"}, {ID: "deep", ReasoningEfforts: []string{"high"}}},
		},
	})
	for _, test := range []struct{ profile, model, effort, runs string }{
		{"cli", "deep", "low", "deep"},
		{"cli", "deep-alias", "low", "deep"}, // an alias that the option replaced
		{"cli", "removed", "low", ""},
		{"api", "deep", "high", "deep"},
		{"api", "deep", "", "deep"},
		{"api", "", "", "default"},
		{"api", "removed", "", ""},
		{"api", "removed", "high", ""},
	} {
		ran := ""
		run := newTestRun(t, runnerFunc(func(_ context.Context, session agents.Session) (agents.Result, error) {
			ran = session.Profile.Model
			if session.Profile.ReasoningEffort != test.effort {
				t.Errorf("%+v: effort %q", test, session.Profile.ReasoningEffort)
			}
			return agents.Result{Accepted: true}, nil
		}), accepted)
		run.Profiles = profiles
		claim := testClaim("request")
		claimed := time.Now()
		claim.ProfileID, claim.ModelIdentifier, claim.ReasoningEffort, claim.CreatedAt, claim.ClaimedAt = test.profile, test.model, test.effort, claimed.Add(-time.Second), &claimed
		run.runTask(context.Background(), claim)
		if report := run.report(t); ran != test.runs || (report.Category == "") != (test.runs != "") || (test.runs != "" && report.Model != test.runs) {
			t.Errorf("%+v: ran %q, report %+v", test, ran, report)
		}
	}
}

// A task type may ask for less than the profile allows, never for more.
func TestTaskLimitsNarrowTheProfile(t *testing.T) {
	for _, test := range []struct{ steps, tokens, wantSteps, wantTokens int }{{0, 0, 12, 4000}, {3, 1200, 3, 1200}, {50, 9000, 12, 4000}} {
		got, err := resolveProfile(agents.ModelProfile{MaxSteps: 12, MaxOutputTokens: 4000}, agents.Claim{}, agents.Task{MaxSteps: test.steps, MaxOutputTokens: test.tokens})
		if err != nil || got.MaxSteps != test.wantSteps || got.MaxOutputTokens != test.wantTokens {
			t.Errorf("%+v: %d steps, %d tokens, %v", test, got.MaxSteps, got.MaxOutputTokens, err)
		}
	}
}

// A task that froze no choice runs the configured model with its default effort. A task
// that froze the model alone keeps the provider's own effort.
func TestUnfrozenTaskUsesTheDefaultEffort(t *testing.T) {
	profile := agents.ModelProfile{Provider: "gemini", Runtime: "api", Model: "flash", MaxSteps: 1, ModelOptions: []agents.ModelOption{
		{ID: "flash", ReasoningEfforts: []string{"low", "high"}, DefaultReasoningEffort: "low"},
	}}
	for _, test := range []struct{ model, effort, want string }{{"", "", "low"}, {"flash", "", ""}, {"flash", "high", "high"}} {
		got, err := resolveProfile(profile, agents.Claim{ModelIdentifier: test.model, ReasoningEffort: test.effort}, agents.Task{})
		if err != nil || got.Model != "flash" || got.ReasoningEffort != test.want {
			t.Errorf("%+v: model %q, effort %q, %v", test, got.Model, got.ReasoningEffort, err)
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
		if taskRunner, err := defaultRunner(profile); err != nil || taskRunner == nil {
			t.Fatalf("profile=%#v err=%v", profile, err)
		}
	}
	t.Setenv("RUNNER_KEY", "key")
	apiProfile := agents.ModelProfile{Runtime: "api", Provider: "anthropic", CredentialEnvironmentVariable: "RUNNER_KEY", Model: "claude-opus-5-5", ReasoningEffort: "high"}
	taskRunner, err := defaultRunner(apiProfile)
	apiRunner, ok := taskRunner.(runner.APIRunner)
	if err != nil || !ok || !apiRunner.PrefetchContext {
		t.Fatalf("API runner=%#v err=%v, want a prefetching runner", taskRunner, err)
	}
	if provider := apiRunner.Provider.(*providers.Anthropic); provider.APIKey != "key" || provider.Model != "claude-opus-5-5" || provider.ReasoningEffort != "high" {
		t.Fatalf("API provider=%+v", provider)
	}
	taskRunner, err = defaultRunner(agents.ModelProfile{Runtime: "cli", Provider: "codex-cli", Model: "gpt-5.6-luna"})
	cliRunner, ok := taskRunner.(runner.CLIRunner)
	if err != nil || !ok || cliRunner.Model != "gpt-5.6-luna" || !cliRunner.PrefetchContext {
		t.Fatalf("CLI runner=%#v err=%v", taskRunner, err)
	}
	optOut := false
	taskRunner, _ = defaultRunner(agents.ModelProfile{Runtime: "cli", Provider: "codex-cli", PrefetchContext: &optOut})
	if taskRunner.(runner.CLIRunner).PrefetchContext {
		t.Fatal("explicit prefetchContext: false still prefetched")
	}
	apiProfile.PrefetchContext = &optOut
	if taskRunner, _ = defaultRunner(apiProfile); taskRunner.(runner.APIRunner).PrefetchContext {
		t.Fatal("explicit prefetchContext: false still prefetched for an API runner")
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
