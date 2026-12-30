// Runs one claimed task from start to finish: picks the model and its runner, bounds the run
// by the claim's deadline, and reports how it ended.

package worker

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/redact"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
)

// finishTimeout bounds the report on a run. The report still goes out after shutdown cancels
// the run, within the agent's shutdown timeout.
const finishTimeout = 5 * time.Second

// taskRun is one run of a claimed task.
type taskRun struct {
	logger  *slog.Logger
	started time.Time
	claim   agents.Claim
	profile agents.ModelProfile
}

func (e *Executor) runTask(parent context.Context, claim agents.Claim) {
	run := taskRun{started: time.Now(), claim: claim}
	run.logger = e.logger().With("worker_id", e.WorkerID, "request_id", claim.RequestID, "task_type", claim.TaskType, "profile_id", claim.ProfileID)
	session, taskRunner, missing, err := e.prepare(claim)
	run.profile = session.Profile
	parent = tracing.ContextWithTrace(parent, claim.Traceparent, claim.Tracestate)
	parent = tracing.WithDecisionMetadata(parent, session.Task.TraceAttributes...)
	parent, span := tracing.StartDecision(parent, claim.RequestID)
	defer span.End()
	span.SetAttributes(attribute.String("langfuse.trace.metadata.profile_id", claim.ProfileID))
	if claim.ClaimedAt != nil && !claim.CreatedAt.IsZero() {
		span.SetAttributes(attribute.Int64("battlefield.queue_wait_ms", claim.ClaimedAt.Sub(claim.CreatedAt).Milliseconds()))
	}
	if err != nil {
		e.finishRun(parent, run, agents.Result{ErrorCategory: missing}, "not_started", err)
		return
	}
	span.SetAttributes(attribute.String("gen_ai.request.model", run.profile.ModelLabel), attribute.String("battlefield.reasoning_effort", run.profile.ReasoningEffort))
	run.logger.InfoContext(parent, "agent_task_started", "provider", run.profile.Provider, "runtime", run.profile.Runtime)
	policy, stopPolicy := e.watchPolicy(parent)
	defer stopPolicy()
	// The deadline comes from the database, so a claim that arrives late does not run longer
	// than its slot and its token last.
	ctx, cancel := context.WithDeadline(policy, claim.ExecutionDeadline)
	defer cancel()
	result, err := taskRunner.Run(ctx, session)
	e.finishRun(parent, run, result, runnerOutcome(ctx, err, result.Accepted), err)
}

// prepare gathers what a claim needs to run here. On an error it names the error category of
// the first thing that is missing.
func (e *Executor) prepare(claim agents.Claim) (session agents.Session, taskRunner agents.Runner, missing string, err error) {
	session = agents.Session{RequestID: claim.RequestID, CapabilityToken: claim.CapabilityToken, MCPURL: e.MCPURL}
	build := e.TaskTypes[claim.TaskType]
	if build == nil {
		return session, nil, "unsupported_task", errors.New("this worker does not run the task type")
	}
	if session.Task, err = build(claim); err != nil {
		return session, nil, "unsupported_task", fmt.Errorf("read the claimed task: %w", err)
	}
	if claim.CapabilityToken == "" {
		return session, nil, "capability", errors.New("the claim carries no capability token")
	}
	if session.Profile, err = e.Profiles.Require(claim.ProfileID); err != nil {
		return session, nil, "profile_unavailable", err
	}
	if session.Profile, err = resolveProfile(session.Profile, claim, session.Task); err != nil {
		return session, nil, "model_selection_unavailable", err
	}
	factory := e.RunnerFactory
	if factory == nil {
		factory = defaultRunner
	}
	if taskRunner, err = factory(session.Profile); err != nil {
		return session, nil, "provider_unavailable", err
	}
	return session, taskRunner, "", nil
}

// resolveProfile applies the model choice that the claim froze and the limits of its task.
// It fails when the profile no longer lists the model, rather than running another one.
func resolveProfile(profile agents.ModelProfile, claim agents.Claim, task agents.Task) (agents.ModelProfile, error) {
	if claim.ModelIdentifier != "" || claim.ReasoningEffort != "" {
		model, _, err := agents.ResolveModelSelection(profile, claim.ModelIdentifier, claim.ReasoningEffort)
		if err != nil {
			return profile, err
		}
		profile.Model, profile.ModelLabel = model, model
		// Empty effort is the frozen model-default choice, even if configuration changed.
		profile.ReasoningEffort = claim.ReasoningEffort
	}
	if task.MaxSteps > 0 {
		profile.MaxSteps = min(task.MaxSteps, max(1, profile.MaxSteps))
	}
	if task.MaxOutputTokens > 0 {
		profile.MaxOutputTokens = min(task.MaxOutputTokens, max(1, profile.MaxOutputTokens))
	}
	return profile, nil
}

// finishRun reports the end of a run. The gateway has the last word on it: a run that ended
// well without an accepted answer failed, and one that failed after its answer succeeded.
func (e *Executor) finishRun(ctx context.Context, run taskRun, result agents.Result, outcome string, runErr error) {
	if result.ProviderData == nil {
		result.ProviderData = map[string]any{}
	}
	span := trace.SpanFromContext(ctx)
	if span.IsRecording() {
		result.ProviderData["aiTraceId"] = tracing.DecisionTraceID(run.claim.RequestID)
	}
	result.ProviderData["runnerDurationMs"] = time.Since(run.started).Milliseconds()
	category := ""
	if runErr != nil || !result.Accepted {
		category = cmp.Or(result.ErrorCategory, "runner")
		result.ProviderData["runnerOutcome"] = outcome
	}
	response, err := e.finish(ctx, agents.FinishRequest{
		RequestID: run.claim.RequestID, TaskType: run.claim.TaskType, Category: category, Model: run.profile.Model, Usage: result.Usage, Metadata: result.ProviderData,
	})
	switch {
	case err != nil:
		if category != "" {
			run.log(ctx, slog.LevelWarn, "agent_task_failed", result.Usage, outcome, runErr, "error_category", category)
		}
		run.logger.ErrorContext(ctx, "agent_task_report_failed", "error", err)
		category = cmp.Or(category, "report_failed")
	case response.Accepted:
		category = ""
		run.log(ctx, slog.LevelInfo, "agent_task_completed", result.Usage, outcome, runErr)
	default:
		if category == "" {
			category, outcome = response.ErrorCategory, "not_accepted"
		}
		run.log(ctx, slog.LevelWarn, "agent_task_failed", result.Usage, outcome, runErr, "error_category", category)
	}
	tracing.AIOutcome(span, category != "", category)
}

// log records how the run ended. It includes a bounded, credential-redacted error detail so
// operators can tell provider limits and CLI errors apart without the CLI's full output.
func (run taskRun) log(ctx context.Context, level slog.Level, event string, usage agents.Usage, outcome string, runErr error, attributes ...any) {
	attributes = append(attributes, "runner_outcome", outcome, "provider", run.profile.Provider, "runtime", run.profile.Runtime,
		"duration_ms", time.Since(run.started).Milliseconds(), "input_tokens", usage.InputTokens, "output_tokens", usage.OutputTokens, "provider_requests", usage.Requests)
	if runErr != nil {
		// redact first: a string attribute bypasses the handler's typed-error redaction.
		attributes = append(attributes, "error", runner.CLIFailureDetail(redact.Error(runErr)))
	}
	run.logger.Log(ctx, level, event, attributes...)
}

func runnerOutcome(ctx context.Context, err error, accepted bool) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return "canceled"
	}
	if err != nil {
		return "execution_error"
	}
	if !accepted {
		return "not_accepted"
	}
	return "completed"
}

func defaultRunner(profile agents.ModelProfile) (agents.Runner, error) {
	if profile.Runtime == "cli" {
		return runner.CLIRunner{Provider: profile.Provider, Model: profile.Model, ReasoningEffort: profile.ReasoningEffort, PrefetchContext: profile.PrefetchesContext()}, nil
	}
	key, model := os.Getenv(profile.CredentialEnvironmentVariable), profile.Model
	var provider agents.TurnProvider
	switch profile.Provider {
	case "openai":
		provider = &providers.OpenAI{APIKey: key, Model: model, ReasoningEffort: profile.ReasoningEffort}
	case "gemini":
		provider = &providers.Gemini{APIKey: key, Model: model, ReasoningEffort: profile.ReasoningEffort}
	case "anthropic":
		provider = &providers.Anthropic{APIKey: key, Model: model, ReasoningEffort: profile.ReasoningEffort}
	default:
		return nil, fmt.Errorf("unsupported provider %q", profile.Provider)
	}
	return runner.APIRunner{Provider: provider, PrefetchContext: profile.PrefetchesContext()}, nil
}

// errRefused is an answer from the gateway that a repeated report would get again.
var errRefused = errors.New("agent finish refused")

// finish sends the report, again after a passing failure. It is detached from the run's
// cancellation, so a run that shutdown interrupts still reports.
func (e *Executor) finish(ctx context.Context, report agents.FinishRequest) (agents.FinishResponse, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	payload, err := json.Marshal(report)
	if err != nil {
		return agents.FinishResponse{}, err
	}
	for attempt := 1; ; attempt++ {
		response, err := e.finishOnce(ctx, payload)
		if err == nil || errors.Is(err, errRefused) || attempt == 3 || !waitFor(ctx, time.Duration(attempt)*100*time.Millisecond) {
			return response, err
		}
	}
}

func (e *Executor) finishOnce(ctx context.Context, payload []byte) (agents.FinishResponse, error) {
	var result agents.FinishResponse
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.serviceURL("/internal/agent/finish"), bytes.NewReader(payload))
	if err != nil {
		return result, err
	}
	request.Header.Set("Authorization", bearerPrefix+e.Secret)
	response, err := e.Client.Do(request)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	if response.StatusCode/100 == 4 {
		return result, fmt.Errorf("%w: HTTP %d", errRefused, response.StatusCode)
	}
	if response.StatusCode/100 != 2 {
		return result, fmt.Errorf("agent finish status %d", response.StatusCode)
	}
	return result, json.NewDecoder(response.Body).Decode(&result)
}
