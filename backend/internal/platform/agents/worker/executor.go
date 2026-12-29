// Claims compatible model work from the AI gateway within the configured concurrency limit and
// reports execution outcomes.

// Package worker is the model agent's job executor, run by cmd/agent both in the cluster
// (API profiles) and on the CLI host (subscription CLI profiles). It pulls jobs that the
// AI gateway's dispatch API hands out, runs each through the matching runner, and reports
// usage or failure back. WorkerID keeps the claim protocol's workerId name.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/errgroup"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/profile"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/redact"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
)

const bearerPrefix = "Bearer "

// outcomeReportTimeout bounds each job's final failure or usage report, which runs after
// shutdown cancels the job, within the agent's shutdown timeout.
const outcomeReportTimeout = 5 * time.Second

var errTransientClaim = errors.New("transient agent claim failure")

var errNoAcceptedPlan = errors.New("decision has no accepted plan")

// Jobs are the two kinds of job a worker runs. The service that creates the jobs supplies
// them.
type Jobs struct {
	// Decision jobs run the model their claim froze and report usage or a failure. A claim
	// that names no job type is a decision.
	Decision JobType
	// Generation jobs write one short text within tight limits and report once at the end.
	Generation JobType
}

// JobType is the name the gateway gives a job, and what a claim with that name asks of the
// model.
type JobType struct {
	Name string
	Task func(claim json.RawMessage) (agents.Task, error)
}

func (j Jobs) validate() error {
	if j.Decision.Name == "" || j.Decision.Task == nil || j.Generation.Name == "" || j.Generation.Task == nil {
		return errors.New("agent job types are required")
	}
	return nil
}

type Executor struct {
	Jobs                                     Jobs
	PolicyPolling                            bool
	MCPURL, Secret, WorkerID                 string
	Profiles                                 *profile.Registry
	PollInterval, ClaimWait, DecisionTimeout time.Duration
	Concurrency                              int
	Client                                   *http.Client
	RunnerFactory                            func(agents.ModelProfile) (agents.Runner, error)
	Logger                                   *slog.Logger
	ready                                    atomic.Bool
	// slots guards draining and active: a claim starts only while not draining, so
	// once Drain returns, active only falls and reaching zero means the worker is idle.
	slots    sync.Mutex
	draining bool
	active   int
}

func (e *Executor) Ready() bool { return e.ready.Load() }

// Status is the worker's drain state: whether it has stopped claiming, how many claims
// or decisions are still in progress, and its configured concurrency. Profiles lists
// the profile IDs it claims work for, and Unavailable the reason each other configured
// profile cannot run here, so a launcher advertises only what this worker serves.
type Status struct {
	Draining    bool              `json:"draining"`
	Active      int               `json:"active"`
	Concurrency int               `json:"concurrency"`
	Profiles    []string          `json:"profiles"`
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

func (e *Executor) Status() Status {
	profiles, unavailable := e.profileAvailability()
	e.slots.Lock()
	defer e.slots.Unlock()
	return Status{Draining: e.draining, Active: e.active, Concurrency: e.Concurrency, Profiles: profiles, Unavailable: unavailable}
}

// profileAvailability splits the configured profiles into those this worker executes
// and the reasons the others cannot run.
func (e *Executor) profileAvailability() ([]string, map[string]string) {
	served := []string{}
	if e.Profiles == nil {
		return served, nil
	}
	var unavailable map[string]string
	for _, profile := range e.Profiles.List() {
		if profile.Available {
			served = append(served, profile.ID)
			continue
		}
		if unavailable == nil {
			unavailable = map[string]string{}
		}
		unavailable[profile.ID] = profile.UnavailableReason
	}
	return served, unavailable
}

// Drain stops new claims. Claims and decisions already in progress finish normally,
// so an operator can restart the worker once Status reports no active work.
func (e *Executor) Drain() {
	e.setDraining(true)
}

// Resume undoes Drain, for example when an upgrade is abandoned.
func (e *Executor) Resume() {
	e.setDraining(false)
}

func (e *Executor) setDraining(draining bool) {
	e.slots.Lock()
	changed := e.draining != draining
	e.draining = draining
	e.slots.Unlock()
	if changed {
		e.logger().Info("agent_worker_draining", "worker_id", e.WorkerID, "draining", draining)
	}
}

// acquire reserves a slot for one claim and the decision it may return.
func (e *Executor) acquire() bool {
	e.slots.Lock()
	defer e.slots.Unlock()
	if e.draining {
		return false
	}
	e.active++
	return true
}

func (e *Executor) release() {
	e.slots.Lock()
	e.active--
	e.slots.Unlock()
}

// serviceURL resolves a path on the AI gateway that serves the configured /mcp
// endpoint, such as the agent dispatch API or the generation MCP endpoint.
func (e *Executor) serviceURL(path string) string {
	return strings.TrimSuffix(strings.TrimRight(e.MCPURL, "/"), "/mcp") + path
}

func (e *Executor) Run(ctx context.Context) error {
	if e.Concurrency < 1 {
		return errors.New("agent concurrency must be at least one")
	}
	if err := e.Jobs.validate(); err != nil {
		return err
	}
	if e.Client == nil {
		e.Client = tracing.HTTPClient(nil)
	}
	if e.Profiles == nil {
		return errors.New("agent profile registry is required")
	}
	if e.PollInterval <= 0 {
		e.PollInterval = time.Second
	}
	if e.ClaimWait <= 0 {
		e.ClaimWait = 5 * time.Second
	}
	profileIDs, unavailable := e.profileAvailability()
	logger := e.logger()
	for id, reason := range unavailable {
		logger.WarnContext(ctx, "agent_profile_unavailable", "worker_id", e.WorkerID, "profile_id", id, "reason", reason)
	}
	logger.InfoContext(ctx, "agent_worker_ready", "worker_id", e.WorkerID, "concurrency", e.Concurrency, "profile_ids", profileIDs)
	e.ready.Store(true)
	defer func() {
		e.ready.Store(false)
		logger.Info("agent_worker_stopped", "worker_id", e.WorkerID)
	}()
	group, groupContext := errgroup.WithContext(ctx)
	for range e.Concurrency {
		group.Go(func() error { return e.runClaimLoop(groupContext, profileIDs) })
	}
	return group.Wait()
}

func (e *Executor) runClaimLoop(ctx context.Context, profileIDs []string) error {
	for ctx.Err() == nil {
		if len(profileIDs) == 0 || !e.acquire() {
			if !waitFor(ctx, e.PollInterval) {
				return nil
			}
			continue
		}
		err := e.claimAndRun(ctx, profileIDs)
		e.release()
		if err != nil {
			return err
		}
	}
	return nil
}

func (e *Executor) claimAndRun(ctx context.Context, profileIDs []string) error {
	job, ok, err := e.claim(ctx, profileIDs)
	if err != nil {
		return e.handleClaimError(ctx, err)
	}
	if !ok {
		return nil
	}
	e.logger().InfoContext(ctx, "decision_claimed", "worker_id", e.WorkerID, "request_id", job.RequestID, "profile_id", job.ProfileID)
	// Each claim loop owns one concurrency slot, so a leased decision is
	// always executed immediately instead of waiting behind another job.
	e.runClaimedJob(ctx, job)
	return nil
}

func (e *Executor) handleClaimError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	e.logger().ErrorContext(ctx, "decision_claim_failed", "worker_id", e.WorkerID, "error", err)
	if !errors.Is(err, errTransientClaim) {
		return err
	}
	waitFor(ctx, e.PollInterval)
	return nil
}

func waitFor(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

type job struct {
	CreatedAt         time.Time  `json:"createdAt"`
	ClaimedAt         *time.Time `json:"claimedAt"`
	ModelIdentifier   string     `json:"modelIdentifier"`
	ReasoningEffort   string     `json:"reasoningEffort"`
	ExecutionDeadline time.Time  `json:"executionDeadline"`
	CapabilityToken   string     `json:"capabilityToken"`
	Attempt           int        `json:"attempt"`

	JobType                 string `json:"jobType"`
	ExecutionTimeoutSeconds int    `json:"executionTimeoutSeconds"`
	RequestID               string `json:"requestId"`
	ProfileID               string `json:"profileId"`
	Traceparent             string `json:"traceparent"`
	Tracestate              string `json:"tracestate"`

	task agents.Task
}

type jobRun struct {
	logger    *slog.Logger
	started   time.Time
	requestID string
	profile   agents.ModelProfile
}

// logFailure includes a bounded, credential-redacted error detail so operators can
// tell provider limits and CLI errors apart without the CLI's full output.
func (run jobRun) logFailure(ctx context.Context, category, outcome string, runErr error) {
	attributes := []any{"provider", run.profile.Provider, "runtime", run.profile.Runtime, "error_category", category, "runner_outcome", outcome, "duration_ms", time.Since(run.started).Milliseconds()}
	if runErr != nil {
		// redact first: a string attribute bypasses the handler's typed-error redaction.
		attributes = append(attributes, "error", runner.CLIFailureDetail(redact.Error(runErr)))
	}
	run.logger.WarnContext(ctx, "decision_runner_failed", attributes...)
}

func (e *Executor) claim(ctx context.Context, profileIDs []string) (job, bool, error) {
	payload, _ := json.Marshal(map[string]any{
		"selectionVersion": 1, "apiModelSelection": true, "workerId": e.WorkerID, "leaseSeconds": int(e.DecisionTimeout.Seconds()) + 5,
		"waitSeconds": max(1, min(20, int(e.ClaimWait.Seconds()))), "profileIds": profileIDs, "jobTypes": []string{e.Jobs.Decision.Name, e.Jobs.Generation.Name},
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.serviceURL("/internal/agent/claim"), bytes.NewReader(payload))
	if err != nil {
		return job{}, false, err
	}
	request.Header.Set("Authorization", bearerPrefix+e.Secret)
	response, err := e.Client.Do(request)
	if err != nil {
		return job{}, false, fmt.Errorf("%w: %w", errTransientClaim, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return job{}, false, nil
	}
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
		return job{}, false, fmt.Errorf("%w: HTTP %d", errTransientClaim, response.StatusCode)
	}
	if response.StatusCode/100 != 2 {
		return job{}, false, fmt.Errorf("agent claim status %d", response.StatusCode)
	}
	value, err := e.decodeClaim(response.Body)
	return value, err == nil, err
}

// decodeClaim reads a claimed job and has its job type build the task from the same claim.
func (e *Executor) decodeClaim(body io.Reader) (job, error) {
	var claim json.RawMessage
	if err := json.NewDecoder(body).Decode(&claim); err != nil {
		return job{}, err
	}
	var value job
	if err := json.Unmarshal(claim, &value); err != nil {
		return job{}, err
	}
	task, err := e.jobType(value).Task(claim)
	if err != nil {
		return job{}, fmt.Errorf("read claimed job: %w", err)
	}
	value.task = task
	return value, nil
}

func (e *Executor) jobType(job job) JobType {
	if job.JobType == e.Jobs.Generation.Name {
		return e.Jobs.Generation
	}
	return e.Jobs.Decision
}

func (e *Executor) runJob(parent context.Context, job job) {
	parent = tracing.ContextWithTrace(parent, job.Traceparent, job.Tracestate)
	parent = tracing.WithDecisionMetadata(parent, append(slices.Clone(job.task.TraceAttributes),
		attribute.Int("langfuse.trace.metadata.attempt", job.Attempt))...)
	parent, span := tracing.StartDecision(parent, job.RequestID)
	span.SetAttributes(attribute.String("langfuse.trace.metadata.profile_id", job.ProfileID))
	defer span.End()
	started := time.Now()
	if job.ClaimedAt != nil && !job.CreatedAt.IsZero() {
		span.SetAttributes(attribute.Int64("battlefield.queue_wait_ms", job.ClaimedAt.Sub(job.CreatedAt).Milliseconds()))
	}
	logger := e.logger().With("worker_id", e.WorkerID, "request_id", job.RequestID, "profile_id", job.ProfileID)
	profile, err := e.Profiles.Require(job.ProfileID)
	if err != nil {
		e.reportJobFailure(parent, logger, started, job.RequestID, "profile_unavailable", "profile_unavailable", agents.Result{})
		return
	}
	profile, err = resolveJobProfile(profile, job)
	if err != nil {
		e.reportJobFailure(parent, logger, started, job.RequestID, "model_selection_unavailable", "model_selection_unavailable", agents.Result{})
		return
	}
	span.SetAttributes(attribute.String("gen_ai.request.model", profile.ModelLabel), attribute.String("battlefield.reasoning_effort", profile.ReasoningEffort))
	logger.InfoContext(parent, "decision_runner_started", "provider", profile.Provider, "runtime", profile.Runtime)
	policy, stopPolicy := e.watchPolicy(parent)
	defer stopPolicy()
	ctx, cancel := e.executionContext(policy, job, e.DecisionTimeout)
	defer cancel()
	token := job.CapabilityToken
	if token == "" {
		e.reportJobFailure(parent, logger, started, job.RequestID, "capability", "capability_error", agents.Result{})
		return
	}
	factory := e.RunnerFactory
	if factory == nil {
		factory = defaultRunner
	}
	decisionRunner, err := factory(profile)
	if err != nil {
		e.reportJobFailure(parent, logger, started, job.RequestID, "provider_unavailable", "provider_unavailable", agents.Result{})
		return
	}
	result, err := decisionRunner.Run(
		ctx,
		agents.Session{RequestID: job.RequestID, CapabilityToken: token, MCPURL: e.MCPURL, Profile: profile, Task: job.task},
	)
	if result.ProviderData == nil {
		result.ProviderData = map[string]any{}
	}
	if span.IsRecording() {
		result.ProviderData["aiTraceId"] = tracing.DecisionTraceID(job.RequestID)
	}
	tracing.AIOutcome(span, err != nil || !result.Accepted, result.ErrorCategory)
	e.finishJob(parent, ctx, jobRun{logger: logger, started: started, requestID: job.RequestID, profile: profile}, result, err)
}

// resolveJobProfile applies the job's frozen model choice. It fails when the profile no
// longer lists the model, rather than running another one.
func resolveJobProfile(profile agents.ModelProfile, job job) (agents.ModelProfile, error) {
	if job.ModelIdentifier == "" && job.ReasoningEffort == "" {
		return profile, nil
	}
	model, _, err := agents.ResolveModelSelection(profile, job.ModelIdentifier, job.ReasoningEffort)
	if err != nil {
		return agents.ModelProfile{}, err
	}
	profile.Model, profile.ModelLabel = model, model
	// Empty effort is the frozen model-default choice, even if configuration changed.
	profile.ReasoningEffort = job.ReasoningEffort
	return profile, nil
}

func (e *Executor) finishJob(parent, runContext context.Context, run jobRun, result agents.Result, runErr error) {
	if result.ProviderData == nil {
		result.ProviderData = map[string]any{}
	}
	result.ProviderData["runnerDurationMs"] = time.Since(run.started).Milliseconds()
	tracing.AIOutcome(trace.SpanFromContext(parent), runErr != nil || !result.Accepted, result.ErrorCategory)
	if runErr != nil || !result.Accepted {
		category := result.ErrorCategory
		if category == "" {
			category = "runner"
		}
		outcome := runnerOutcome(runContext, runErr, result.Accepted)
		if result.ProviderData == nil {
			result.ProviderData = map[string]any{}
		}
		result.ProviderData["runnerOutcome"] = outcome
		run.logFailure(parent, category, outcome, runErr)
		if reportErr := e.fail(parent, run.requestID, category, result); reportErr != nil {
			run.logger.ErrorContext(parent, "decision_failure_report_failed", "error", reportErr)
		}
		return
	}
	if reportErr := e.reportUsage(parent, run.requestID, result); reportErr != nil {
		if errors.Is(reportErr, errNoAcceptedPlan) {
			result.Accepted = false
			result.ErrorCategory = "plan_not_submitted"
			e.finishJob(parent, runContext, run, result, reportErr)
		} else {
			tracing.AIOutcome(trace.SpanFromContext(parent), true, "usage_report_failed")
			run.logger.ErrorContext(parent, "decision_usage_report_failed", "error", reportErr)
		}
		return
	}
	run.logger.InfoContext(
		parent,
		"decision_runner_completed",
		"provider",
		run.profile.Provider,
		"runtime",
		run.profile.Runtime,
		"duration_ms",
		time.Since(run.started).Milliseconds(),
		"input_tokens",
		result.Usage.InputTokens,
		"output_tokens",
		result.Usage.OutputTokens,
		"provider_requests",
		result.Usage.Requests,
	)
}

func (e *Executor) reportJobFailure(ctx context.Context, logger *slog.Logger, started time.Time, requestID, category, outcome string, result agents.Result) {
	tracing.AIOutcome(trace.SpanFromContext(ctx), true, category)
	logger.WarnContext(ctx, "decision_runner_failed", "error_category", category, "runner_outcome", outcome, "duration_ms", time.Since(started).Milliseconds())
	if err := e.fail(ctx, requestID, category, result); err != nil {
		logger.ErrorContext(ctx, "decision_failure_report_failed", "error", err)
	}
}

func (e *Executor) logger() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.Default()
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

// reportContext detaches a job's outcome report from the job's cancellation, so a job
// that shutdown interrupts still reports, and bounds the report.
func reportContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), outcomeReportTimeout)
}

func (e *Executor) reportUsage(ctx context.Context, requestID string, result agents.Result) error {
	ctx, cancel := reportContext(ctx)
	defer cancel()
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		err = e.reportUsageOnce(ctx, requestID, result)
		if err == nil || errors.Is(err, errNoAcceptedPlan) || ctx.Err() != nil {
			return err
		}
		if attempt < 2 {
			timer := time.NewTimer(time.Duration(attempt+1) * 100 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
	return err
}

func (e *Executor) reportUsageOnce(ctx context.Context, requestID string, result agents.Result) error {
	payload, _ := json.Marshal(map[string]any{"requestId": requestID, "usage": result.Usage, "metadata": result.ProviderData})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.serviceURL("/internal/agent/usage"), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", bearerPrefix+e.Secret)
	response, err := e.Client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		if response.StatusCode == http.StatusConflict {
			return errNoAcceptedPlan
		}
		return fmt.Errorf("agent usage status %d", response.StatusCode)
	}
	return nil
}

func (e *Executor) fail(ctx context.Context, requestID, category string, result agents.Result) error {
	ctx, cancel := reportContext(ctx)
	defer cancel()
	payload, _ := json.Marshal(map[string]any{"requestId": requestID, "category": category, "usage": result.Usage, "metadata": result.ProviderData})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.serviceURL("/internal/agent/fail"), bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", bearerPrefix+e.Secret)
	response, err := e.Client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return fmt.Errorf("agent failure status %d", response.StatusCode)
	}
	return nil
}

func (e *Executor) runClaimedJob(ctx context.Context, job job) {
	if job.JobType == e.Jobs.Generation.Name {
		e.runGeneration(ctx, job)
	} else {
		e.runJob(ctx, job)
	}
}
