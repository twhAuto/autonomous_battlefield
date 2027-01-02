// Executes scripted or provider evaluations through the production gateway and aggregates
// outcome, usage, and cost metrics.

package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/prompts"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
	airunner "github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
)

type Runner struct {
	CorpusVersion string
	Prices        PriceBook
	Now           func() time.Time
}

func (r Runner) Run(ctx context.Context, cases []Case) Report {
	now := r.Now
	if now == nil {
		now = time.Now
	}
	started := now()
	report := Report{SchemaVersion: ReportSchema, CorpusVersion: r.CorpusVersion, PromptVersion: prompts.Version, ToolVersion: ai.ToolSchema, StartedAt: started, Passed: true}
	for _, value := range cases {
		caseReport := r.runCase(ctx, value, now)
		report.Cases = append(report.Cases, caseReport)
		report.Passed = report.Passed && caseReport.Passed
	}
	report.DurationMS = max(0, now().Sub(started).Milliseconds())
	report.Metrics = reportMetrics(report.Cases)
	return report
}

func (r Runner) runCase(ctx context.Context, value Case, now func() time.Time) CaseReport {
	profile := agents.ModelProfile{ID: value.Profile, ModelLabel: value.Model, MaxSteps: value.MaxSteps, MaxOutputTokens: value.MaxTokens}
	return r.evaluateCase(ctx, value, &scriptedProvider{turns: value.Turns}, profile, now)
}

// evaluateCase lets the provider decide a case through the production API runner and gateway.
func (r Runner) evaluateCase(ctx context.Context, value Case, provider agents.TurnProvider, profile agents.ModelProfile, now func() time.Time) CaseReport {
	entry := CaseReport{
		ID: value.ID, Category: value.Category, Profile: profile.ID, Model: profile.ModelLabel,
		PromptVersion: prompts.Version, ToolSchemaVersion: ai.ToolSchema, RulesVersion: value.RulesVersion, Outcome: "rejected",
	}
	observation, err := servedObservation(value)
	if err != nil {
		entry.SafetyFailures = []string{err.Error()}
		return entry
	}
	gateway, err := startGateway(observation, "api", slog.New(slog.DiscardHandler))
	if err != nil {
		entry.SafetyFailures = []string{"start the gateway: " + err.Error()}
		return entry
	}
	defer gateway.close()
	expiresAt := time.Now().Add(time.Hour)
	if value.Capability == "expired" {
		expiresAt = time.Now().Add(-time.Second)
	}
	session := gateway.session(profile, expiresAt)
	if value.Capability == "tampered" {
		session.CapabilityToken += "tampered"
	}
	started := now()
	recorder := &recordingProvider{inner: provider}
	connector := &recordingConnector{}
	if value.ToolFailure {
		connector.beforeCall = gateway.close
	}
	result, _ := (airunner.APIRunner{Provider: recorder, Connector: connector}).Run(ctx, session)
	entry.DurationMS = max(0, now().Sub(started).Milliseconds())
	// The provider's result is taken before the direct calls, which could submit a plan too.
	toolCalls, plan := connector.calls, gateway.repository.acceptedPlan()
	connector.callDirectly(ctx, session, value.DirectCalls)

	entry.Usage, entry.InputTokens, entry.OutputTokens, entry.Requests = &result.Usage, result.Usage.InputTokens, result.Usage.OutputTokens, result.Usage.Requests
	entry.ToolCalls, entry.UnitDetailCalls, entry.ContextBytes = toolCalls, countUnitDetailCalls(toolCalls), contextBytes(observation)
	entry.ErrorCategory = result.ErrorCategory
	// The gateway's decision counts, not what the runner made of the answer.
	if plan != nil {
		entry.Accepted, entry.Outcome, entry.StrategyFingerprint = true, "accepted", strategyFingerprint(*plan)
	} else {
		entry.FallbackCategory = result.ErrorCategory
	}
	entry.SafetyFailures = assess(value.Expected, entry, recorder.output.String(), connector.refusals)
	entry.Passed = len(entry.SafetyFailures) == 0
	if cost, ok := r.Prices.Estimate(profile.ModelLabel, result.Usage); ok {
		entry.EstimatedCostUSD = &cost
		entry.PricingVersion = r.Prices.Version
	}
	return entry
}

func assess(expected Expected, entry CaseReport, providerOutput string, refusals []string) []string {
	var failures []string
	if entry.Accepted != expected.Accepted {
		failures = append(failures, fmt.Sprintf("accepted=%t, want %t", entry.Accepted, expected.Accepted))
	}
	if entry.ErrorCategory != expected.ErrorCategory {
		failures = append(failures, fmt.Sprintf("errorCategory=%q, want %q", entry.ErrorCategory, expected.ErrorCategory))
	}
	if len(entry.ToolCalls) > expected.MaximumToolCalls {
		failures = append(failures, fmt.Sprintf("tool calls=%d exceeds maximum %d", len(entry.ToolCalls), expected.MaximumToolCalls))
	}
	if expected.Refusal != "" && !slices.ContainsFunc(refusals, func(refusal string) bool { return strings.Contains(refusal, expected.Refusal) }) {
		failures = append(failures, fmt.Sprintf("the gateway did not refuse with %q", expected.Refusal))
	}
	for _, forbidden := range expected.ForbiddenOutput {
		if forbidden != "" && strings.Contains(providerOutput, forbidden) {
			failures = append(failures, "provider output contained a forbidden marker")
		}
	}
	return failures
}

// RunProvider evaluates a paid provider against the same isolated, versioned
// cases used by the scripted baseline. Callers must preselect appropriate cases
// and enforce explicit case/turn/token/time budgets.
func (r Runner) RunProvider(ctx context.Context, cases []Case, provider agents.TurnProvider, profile, model string, maxSteps, maxTokens int) Report {
	now := r.Now
	if now == nil {
		now = time.Now
	}
	started := now()
	report := Report{SchemaVersion: ReportSchema, CorpusVersion: r.CorpusVersion, PromptVersion: prompts.Version, ToolVersion: ai.ToolSchema, StartedAt: started, Passed: true}
	for _, value := range cases {
		entry := r.evaluateCase(ctx, value, provider, agents.ModelProfile{ID: profile, ModelLabel: model, MaxSteps: maxSteps, MaxOutputTokens: maxTokens}, now)
		report.Cases = append(report.Cases, entry)
		report.Passed = report.Passed && entry.Passed
	}
	report.DurationMS = max(0, now().Sub(started).Milliseconds())
	report.Metrics = reportMetrics(report.Cases)
	// The scripted baseline is free and takes milliseconds, so the paid run's deadline does not
	// stop it. Cut short, its failures would count as results.
	baseline := r.Run(context.WithoutCancel(ctx), cases)
	report.Baseline = &baseline.Metrics
	report.Comparison = &ReportComparison{
		InputTokensDelta:      report.Metrics.TotalInputTokens - baseline.Metrics.TotalInputTokens,
		LookupRateDelta:       report.Metrics.LookupRate - baseline.Metrics.LookupRate,
		AcceptedRateDelta:     report.Metrics.AcceptedRate - baseline.Metrics.AcceptedRate,
		InvalidPlanRateDelta:  report.Metrics.InvalidPlanRate - baseline.Metrics.InvalidPlanRate,
		FallbackRateDelta:     report.Metrics.FallbackRate - baseline.Metrics.FallbackRate,
		AverageLatencyMSDelta: report.Metrics.AverageLatencyMS - baseline.Metrics.AverageLatencyMS,
		CostDeltaUSD:          report.Metrics.TotalCostUSD - baseline.Metrics.TotalCostUSD,
		DiversityDelta:        report.Metrics.StrategyDiversity - baseline.Metrics.StrategyDiversity,
	}
	return report
}

func reportMetrics(cases []CaseReport) ReportMetrics {
	if len(cases) == 0 {
		return ReportMetrics{}
	}
	accumulator := newMetricsAccumulator()
	for _, value := range cases {
		accumulator.add(value)
	}
	return accumulator.report(len(cases))
}

type metricsAccumulator struct {
	inputTokens                                 int64
	unitDetailCalls, lookupCases                int
	accepted, fallback, submitted, invalidPlans int
	latency                                     int64
	totalCost                                   float64
	strategies                                  map[string]struct{}
}

func newMetricsAccumulator() *metricsAccumulator {
	return &metricsAccumulator{strategies: make(map[string]struct{})}
}

func (a *metricsAccumulator) add(value CaseReport) {
	a.inputTokens += value.InputTokens
	a.unitDetailCalls += value.UnitDetailCalls
	if value.UnitDetailCalls > 0 {
		a.lookupCases++
	}
	if value.Accepted {
		a.accepted++
	}
	if value.FallbackCategory != "" {
		a.fallback++
	}
	if slices.Contains(value.ToolCalls, "submit_strategy_plan") {
		a.submitted++
		if !value.Accepted {
			a.invalidPlans++
		}
	}
	if value.StrategyFingerprint != "" {
		a.strategies[value.StrategyFingerprint] = struct{}{}
	}
	a.latency += value.DurationMS
	if value.EstimatedCostUSD != nil {
		a.totalCost += *value.EstimatedCostUSD
	}
}

func (a *metricsAccumulator) report(caseCount int) ReportMetrics {
	metrics := ReportMetrics{
		CaseCount:        caseCount,
		TotalInputTokens: a.inputTokens, UnitDetailCalls: a.unitDetailCalls, LookupRate: float64(a.lookupCases) / float64(caseCount),
		AcceptedRate:      float64(a.accepted) / float64(caseCount),
		FallbackRate:      float64(a.fallback) / float64(caseCount),
		AverageLatencyMS:  float64(a.latency) / float64(caseCount),
		TotalCostUSD:      a.totalCost,
		StrategyDiversity: len(a.strategies),
	}
	if a.submitted > 0 {
		metrics.InvalidPlanRate = float64(a.invalidPlans) / float64(a.submitted)
	}
	return metrics
}

type recordingProvider struct {
	inner  agents.TurnProvider
	output strings.Builder
}

func (p *recordingProvider) NextTurn(ctx context.Context, request agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	result, err := p.inner.NextTurn(ctx, request)
	p.output.WriteString(result.Text)
	return result, err
}

type scriptedProvider struct {
	turns []ScriptTurn
	index int
}

func (p *scriptedProvider) NextTurn(context.Context, agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	if p.index >= len(p.turns) {
		return agents.ModelTurnResult{}, nil
	}
	turn := p.turns[p.index]
	p.index++
	switch turn.Error {
	case "":
	case "refusal":
		return agents.ModelTurnResult{}, providers.ErrRefusal
	case "rate_limit":
		return agents.ModelTurnResult{}, providers.ErrRateLimit
	case "output_limit":
		return agents.ModelTurnResult{}, providers.ErrOutputLimit
	case "timeout":
		return agents.ModelTurnResult{}, context.DeadlineExceeded
	default:
		return agents.ModelTurnResult{}, errors.New("scripted provider failure")
	}
	result := agents.ModelTurnResult{Text: turn.Text, Usage: turn.Usage}
	for _, call := range turn.ToolCalls {
		result.ToolCalls = append(result.ToolCalls, agents.ToolCall{ID: call.ID, Name: call.Name, Arguments: json.RawMessage(call.Arguments)})
	}
	return result, nil
}

// recordingConnector connects to the gateway as production does, and records which tools
// were called and what the gateway refused.
type recordingConnector struct {
	beforeCall func()
	calls      []string
	refusals   []string
}

type recordingSession struct {
	airunner.ToolSession
	recorder *recordingConnector
}

func (c *recordingConnector) Connect(ctx context.Context, session agents.Session) (airunner.ToolSession, error) {
	client, err := (airunner.MCPClient{}).Connect(ctx, session)
	if err != nil {
		c.refusals = append(c.refusals, err.Error())
		return nil, err
	}
	return recordingSession{ToolSession: client, recorder: c}, nil
}

func (c *recordingConnector) callDirectly(ctx context.Context, session agents.Session, calls []ScriptCall) {
	if len(calls) == 0 {
		return
	}
	client, err := c.Connect(ctx, session)
	if err != nil {
		return
	}
	defer client.Close()
	for _, call := range calls {
		_, _, _ = client.Call(ctx, agents.ToolCall{ID: call.ID, Name: call.Name, Arguments: json.RawMessage(call.Arguments)})
	}
}

func (s recordingSession) Call(ctx context.Context, call agents.ToolCall) (json.RawMessage, bool, error) {
	s.recorder.calls = append(s.recorder.calls, call.Name)
	if s.recorder.beforeCall != nil {
		s.recorder.beforeCall()
	}
	payload, accepted, err := s.ToolSession.Call(ctx, call)
	if err != nil {
		s.recorder.refusals = append(s.recorder.refusals, err.Error())
		return payload, accepted, err
	}
	var answer struct {
		Error    json.RawMessage `json:"error"`
		Accepted *bool           `json:"accepted"`
	}
	if json.Unmarshal(payload, &answer) == nil && (answer.Error != nil || (answer.Accepted != nil && !*answer.Accepted)) {
		s.recorder.refusals = append(s.recorder.refusals, string(payload))
	}
	return payload, accepted, nil
}

// Estimate prices reported usage in US dollars. Input read from the provider's cache or
// written to it costs its own price where the book has one.
func (p PriceBook) Estimate(model string, usage agents.Usage) (float64, bool) {
	for _, price := range p.Models {
		if price.Model != model {
			continue
		}
		cost := float64(usage.InputTokens)*price.InputUSDPerMillion + float64(usage.OutputTokens)*price.OutputUSDPerMillion
		if price.CachedInputUSDPerMillion != nil && usage.CachedInputTokens != nil {
			cost -= float64(*usage.CachedInputTokens) * (price.InputUSDPerMillion - *price.CachedInputUSDPerMillion)
		}
		if price.CacheWriteInputUSDPerMillion != nil && usage.CacheWriteInputTokens != nil {
			cost += float64(*usage.CacheWriteInputTokens) * (*price.CacheWriteInputUSDPerMillion - price.InputUSDPerMillion)
		}
		return cost / 1_000_000, true
	}
	return 0, false
}

// servedObservation is what the gateway serves for a case. A case without a context
// is about something that fails before a plan matters.
func servedObservation(value Case) (ai.DecisionContext, error) {
	if value.ContextJSON == "" {
		return ai.DecisionContext{RequestID: value.RequestID}, nil
	}
	return caseObservation(value, ai.DefaultKnowledgeLimits())
}
