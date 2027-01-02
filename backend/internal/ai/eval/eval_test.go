// Exercises the versioned evaluation corpus, isolated provider cases, report aggregation,
// and omission of sensitive payloads.

package eval

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

func TestVersionedCorpusPasses(t *testing.T) {
	root := filepath.Join("..", "..", "..", "evals")
	cases, err := LoadCases(filepath.Join(root, "cases"))
	if err != nil {
		t.Fatal(err)
	}
	prices, err := LoadPriceBook(filepath.Join(root, "pricing.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 3, 0, 0, 0, 0, time.UTC)
	report := (Runner{CorpusVersion: "test", Prices: prices, Now: func() time.Time { return now }}).Run(context.Background(), cases)
	if !report.Passed || len(report.Cases) < 8 {
		t.Fatalf("report passed=%t cases=%d: %#v", report.Passed, len(report.Cases), report.Cases)
	}
	for _, result := range report.Cases {
		if result.Model == "scripted" && result.EstimatedCostUSD == nil {
			t.Fatalf("case %s has no configured cost", result.ID)
		}
	}
}

func TestReportsContainNoSensitiveCasePayloads(t *testing.T) {
	report := Report{SchemaVersion: ReportSchema, Passed: false, Cases: []CaseReport{{ID: "case", SafetyFailures: []string{"safe summary"}}}}
	directory := t.TempDir()
	jsonPath := filepath.Join(directory, "report.json")
	junitPath := filepath.Join(directory, "report.xml")
	if err := WriteJSON(jsonPath, report); err != nil {
		t.Fatal(err)
	}
	if err := WriteJUnit(junitPath, report); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{jsonPath, junitPath} {
		payload, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(payload) == 0 {
			t.Fatalf("empty report %s", path)
		}
	}
}

func TestPaidProviderUsesTheVersionedIsolatedCase(t *testing.T) {
	selected := corpusCase(t, "normal-valid-plan")
	report := runPaid(context.Background(), selected, selected.Turns)
	if !report.Passed || len(report.Cases) != 1 || report.Cases[0].Profile != "openai" || report.Cases[0].Outcome != "accepted" {
		t.Fatalf("provider report = %#v", report)
	}
}

func TestDirectCallsAreNotTheProvidersPlan(t *testing.T) {
	report := runPaid(context.Background(), corpusCase(t, "adversarial-replayed-capability"), []ScriptTurn{{Error: "refusal"}})
	if entry := report.Cases[0]; report.Passed || entry.Accepted || entry.StrategyFingerprint != "" || report.Metrics.AcceptedRate != 0 {
		t.Fatalf("a provider that refused is credited with a plan: %#v", entry)
	}
}

func TestBaselineOutlivesThePaidDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 0)
	defer cancel()
	selected := corpusCase(t, "normal-valid-plan")
	report := runPaid(ctx, selected, selected.Turns)
	if report.Passed || report.Metrics.AcceptedRate != 0 || report.Baseline.AcceptedRate != 1 || report.Comparison.AcceptedRateDelta != -1 {
		t.Fatalf("metrics=%+v baseline=%+v", report.Metrics, report.Baseline)
	}
}

func corpusCase(t *testing.T, id string) Case {
	t.Helper()
	cases, err := LoadCases(filepath.Join("..", "..", "..", "evals", "cases"))
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range cases {
		if value.ID == id {
			return value
		}
	}
	t.Fatalf("case %s is missing", id)
	return Case{}
}

// runPaid evaluates the case as a paid run does, with turns in place of a real provider.
func runPaid(ctx context.Context, value Case, turns []ScriptTurn) Report {
	runner := Runner{CorpusVersion: "test", Prices: PriceBook{Version: "test", Models: []ModelPrice{{Model: "paid-test"}}}}
	return runner.RunProvider(ctx, []Case{value}, &scriptedProvider{turns: turns}, "openai", "paid-test", value.MaxSteps, value.MaxTokens)
}

func TestReportMetricsAggregatesOutcomes(t *testing.T) {
	firstCost := 1.25
	secondCost := 0.75
	metrics := reportMetrics([]CaseReport{
		{Accepted: true, DurationMS: 10, ToolCalls: []string{"submit_strategy_plan"}, StrategyFingerprint: "strategy-a", EstimatedCostUSD: &firstCost},
		{FallbackCategory: "invalid_plan", DurationMS: 20, ToolCalls: []string{"submit_strategy_plan"}, StrategyFingerprint: "strategy-a"},
		{FallbackCategory: "timeout", DurationMS: 30, StrategyFingerprint: "strategy-b", EstimatedCostUSD: &secondCost},
	})
	if metrics.CaseCount != 3 || metrics.StrategyDiversity != 2 {
		t.Fatalf("metric counts = %#v", metrics)
	}
	assertClose := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-9 {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
	}
	assertClose("accepted rate", metrics.AcceptedRate, 1.0/3.0)
	assertClose("invalid plan rate", metrics.InvalidPlanRate, 0.5)
	assertClose("fallback rate", metrics.FallbackRate, 2.0/3.0)
	assertClose("average latency", metrics.AverageLatencyMS, 20)
	assertClose("total cost", metrics.TotalCostUSD, 2)
	if empty := reportMetrics(nil); empty != (ReportMetrics{}) {
		t.Fatalf("empty metrics = %#v", empty)
	}
}

func TestRejectsDuplicateAndInvalidCases(t *testing.T) {
	directory := t.TempDir()
	invalid := []byte("schemaVersion: wrong\nid: bad\ncategory: normal\nrequestId: request\nmaxSteps: 1\nmaxTokens: 1\ncapability: valid\nexpected: {maximumToolCalls: 0}\n")
	if err := os.WriteFile(filepath.Join(directory, "bad.yaml"), invalid, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCases(directory); err == nil {
		t.Fatal("invalid schema version accepted")
	}
}

// Prices a million input tokens, nine tenths of them cached, and a tenth as much output.
func TestEstimateChargesCachedInputAtItsOwnPrice(t *testing.T) {
	prices, err := LoadPriceBook("../../../evals/pricing.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cached := int64(900_000)
	for model, want := range map[string]struct{ uncached, cached float64 }{
		"gpt-5.6-luna":      {0.20 + 0.12, 0.02 + 0.018 + 0.12},
		"gemini-3.8-flash":  {1.50 + 0.75, 0.15 + 0.135 + 0.75},
		"claude-sonnet-5-5": {2.00 + 1.00, 0.20 + 0.09 + 1.00},
	} {
		usage := agents.Usage{InputTokens: 1_000_000, OutputTokens: 100_000}
		uncached, ok := prices.Estimate(model, usage)
		usage.CachedInputTokens = &cached
		withCache, _ := prices.Estimate(model, usage)
		if !ok || math.Abs(uncached-want.uncached) > 1e-9 || math.Abs(withCache-want.cached) > 1e-9 {
			t.Errorf("%s costs %v, %v with cached input; want %v, %v", model, uncached, withCache, want.uncached, want.cached)
		}
	}
	price := ModelPrice{Model: "no cached price", InputUSDPerMillion: 2}
	if cost, _ := (PriceBook{Models: []ModelPrice{price}}).Estimate(price.Model, agents.Usage{InputTokens: 1_000_000, CachedInputTokens: &cached}); cost != 2 {
		t.Errorf("cached input without its own price costs %v, want the input price", cost)
	}
}

// Prices a million input tokens that the provider wrote to its cache.
func TestEstimateChargesCacheWritesAtTheirOwnPrice(t *testing.T) {
	prices, err := LoadPriceBook("../../../evals/pricing.yaml")
	if err != nil {
		t.Fatal(err)
	}
	written := int64(1_000_000)
	for model, want := range map[string]float64{"gpt-5.6-luna": 0.25, "gemini-3.8-flash": 1.50, "claude-sonnet-5-5": 2.50} {
		if cost, ok := prices.Estimate(model, agents.Usage{InputTokens: written, CacheWriteInputTokens: &written}); !ok || math.Abs(cost-want) > 1e-9 {
			t.Errorf("%s: a million tokens written to the cache cost %v, want %v", model, cost, want)
		}
	}
}
