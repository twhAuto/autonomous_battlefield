// Checks which spans the game always keeps, using the spans the API and the engine start.

package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// ruleSampler keeps only the spans AlwaysSample picks.
type ruleSampler struct{}

func (ruleSampler) ShouldSample(span tracesdk.SamplingParameters) tracesdk.SamplingResult {
	if AlwaysSample(span) {
		return tracesdk.SamplingResult{Decision: tracesdk.RecordAndSample}
	}
	return tracesdk.SamplingResult{Decision: tracesdk.Drop}
}
func (ruleSampler) Description() string { return "game rule" }

func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := tracesdk.NewTracerProvider(tracesdk.WithSpanProcessor(recorder), tracesdk.WithSampler(ruleSampler{}))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		_ = provider.Shutdown(context.Background())
	})
	return recorder
}

func TestBattleAttemptsAreAlwaysSampled(t *testing.T) {
	recorder := recordSpans(t)
	_, attempt := tracing.StartQueuedWork(context.Background(), EngineProcessSpan, "", "")
	attempt.End()
	_, other := tracing.StartQueuedWork(context.Background(), "battlefield.engine.other", "", "")
	other.End()
	if spans := recorder.Ended(); len(spans) != 1 || spans[0].Name() != "battlefield.engine.process" {
		t.Fatalf("recorded %d spans; want only the battle attempt", len(spans))
	}
}

func TestBattleCreationRequestsAreAlwaysSampled(t *testing.T) {
	recorder := recordSpans(t)
	handler := tracing.HTTPHandler("battlefield-api.http", http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		response.WriteHeader(http.StatusAccepted)
	}))
	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/v1/battles", nil),
		httptest.NewRequest(http.MethodGet, "/v1/battles", nil),
		httptest.NewRequest(http.MethodPost, "/v1/factions", nil),
	} {
		handler.ServeHTTP(httptest.NewRecorder(), request)
	}
	// A client span for the same call is not the request the API served.
	_, client := otel.Tracer("test").Start(context.Background(), "POST", trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("http.request.method", "POST"), attribute.String("url.path", "/v1/battles")))
	client.End()
	var kept []string
	for _, span := range recorder.Ended() {
		attributes := attribute.NewSet(span.Attributes()...)
		method, _ := attributes.Value("http.request.method")
		path, _ := attributes.Value("url.path")
		kept = append(kept, span.SpanKind().String()+" "+method.AsString()+" "+path.AsString())
	}
	if !slices.Equal(kept, []string{"server POST /v1/battles"}) {
		t.Fatalf("recorded %q; want only the POST /v1/battles server span", kept)
	}
}
