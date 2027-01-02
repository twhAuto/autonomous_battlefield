package runner

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
)

func TestGenerationUsageDoesNotDoubleCountCache(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdk.NewTracerProvider(sdk.WithSpanProcessor(recorder))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(old); _ = provider.Shutdown(context.Background()) })
	ctx := tracing.DecisionContext(context.Background(), "request")
	_, span := generationSpan(ctx, agents.Session{Task: testTask(), Profile: agents.ModelProfile{Model: "test-model"}}, "cli_session")
	cached, written, reasoning := int64(20), int64(7), int64(4)
	finishGeneration(span, agents.Usage{TokensReported: true, InputTokens: 30, OutputTokens: 10, CachedInputTokens: &cached,
		CacheWriteInputTokens: &written, ReasoningOutputTokens: &reasoning}, false)
	var details map[string]int64
	for _, attr := range recorder.Ended()[0].Attributes() {
		if attr.Key == "langfuse.observation.usage_details" {
			_ = json.Unmarshal([]byte(attr.Value.AsString()), &details)
		}
	}
	if details["input"] != 3 || details["input_cached_tokens"] != 20 || details["input_cache_creation"] != 7 ||
		details["output"] != 6 || details["output_reasoning_tokens"] != 4 || len(details) != 5 {
		t.Fatal(details)
	}
	_, missing := generationSpan(ctx, testSession(agents.ModelProfile{}), "cli_session")
	finishGeneration(missing, agents.Usage{}, true)
	for _, attr := range recorder.Ended()[1].Attributes() {
		if attr.Key == "langfuse.observation.usage_details" {
			t.Fatal("invented unknown token usage")
		}
	}
}

// Traces name the model a run used.
func TestGenerationSpanNamesTheModelThatRan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdk.NewTracerProvider(sdk.WithSpanProcessor(recorder))
	old := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(old); _ = provider.Shutdown(context.Background()) })
	for index, runtime := range []string{"api", "cli"} {
		profile := agents.ModelProfile{Runtime: runtime, Model: "chosen-model"}
		_, span := generationSpan(context.Background(), agents.Session{Task: testTask(), Profile: profile}, "api_turn")
		span.End()
		name := ""
		for _, attr := range recorder.Ended()[index].Attributes() {
			if attr.Key == "langfuse.observation.model.name" {
				name = attr.Value.AsString()
			}
		}
		if name != "chosen-model" {
			t.Fatalf("%s: model name = %q", runtime, name)
		}
	}
}

type failedUsageProvider struct{}

func (failedUsageProvider) NextTurn(context.Context, agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	cached := int64(2)
	return agents.ModelTurnResult{Usage: agents.Usage{TokensReported: true, InputTokens: 8, OutputTokens: 3, CachedInputTokens: &cached}}, errors.New("refusal")
}
func TestAPIFailureRetainsReportedUsage(t *testing.T) {
	result, err := (APIRunner{Provider: failedUsageProvider{}, Connector: fakeConnector{&fakeToolSession{}}}).Run(context.Background(), testSession(agents.ModelProfile{MaxSteps: 3}))
	if err == nil || result.Usage.InputTokens != 8 || result.Usage.OutputTokens != 3 || *result.Usage.ModelCalls != 1 || *result.Usage.CachedInputTokens != 2 {
		t.Fatal(result, err)
	}
}
