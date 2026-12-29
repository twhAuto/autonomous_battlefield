// Checks trace propagation, optional exporter setup, sampling validation, and
// HTTP/consumer/database instrumentation.

package tracing

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestTraceContextRoundTrip(t *testing.T) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	spanContext := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}, TraceFlags: trace.FlagsSampled})
	ctx := trace.ContextWithSpanContext(context.Background(), spanContext)
	traceparent, tracestate := TraceContext(ctx)
	if traceparent == "" {
		t.Fatal("traceparent was not injected")
	}
	extracted := trace.SpanContextFromContext(ContextWithTrace(context.Background(), traceparent, tracestate))
	if extracted.TraceID() != spanContext.TraceID() || !extracted.IsRemote() {
		t.Fatalf("extracted span context = %#v", extracted)
	}
}

func TestConfigureTracingDisabledWithoutEndpoint(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	shutdown, err := Configure(context.Background(), "test", nil)
	if err != nil || shutdown == nil {
		t.Fatalf("Configure() error = %v, shutdown nil = %t", err, shutdown == nil)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown() error = %v", err)
	}
}

func TestConfigureTracingRejectsInvalidSamplingRatio(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4318")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "invalid")
	shutdown, err := Configure(context.Background(), "test", nil)
	if err == nil || shutdown != nil {
		t.Fatalf("Configure() error = %v, shutdown nil = %t", err, shutdown == nil)
	}
}

func TestConfigureTracingWithExporter(t *testing.T) {
	previous := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(previous) })
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4318")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "0")
	t.Setenv("BATTLEFIELD_ENVIRONMENT", "test")
	shutdown, err := Configure(context.Background(), "test-service", func(span tracesdk.SamplingParameters) bool { return span.Name == "kept" })
	if err != nil || shutdown == nil {
		t.Fatalf("Configure() error = %v, shutdown nil = %t", err, shutdown == nil)
	}
	for name, want := range map[string]bool{"kept": true, "other": false} {
		if _, span := StartSpan(context.Background(), name); span.SpanContext().IsSampled() != want {
			t.Errorf("span %q sampled = %t with ratio 0, want %t", name, !want, want)
		}
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown() error = %v", err)
	}
}

func TestEnvironment(t *testing.T) {
	t.Setenv("BATTLEFIELD_ENVIRONMENT", "")
	if got := environment(); got != "local" {
		t.Fatalf("environment() = %q", got)
	}
	t.Setenv("BATTLEFIELD_ENVIRONMENT", " staging ")
	if got := environment(); got != "staging" {
		t.Fatalf("environment() = %q", got)
	}
}

func TestHTTPInstrumentation(t *testing.T) {
	called := false
	handler := HTTPHandler("test.request", http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		called = true
		response.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if !called || response.Code != http.StatusNoContent {
		t.Fatalf("handler called=%t status=%d", called, response.Code)
	}

	base := roundTripperFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusAccepted, Body: http.NoBody, Header: make(http.Header)}, nil
	})
	client := HTTPClient(base)
	result, err := client.Get("http://example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := result.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if result.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d", result.StatusCode)
	}
	if client := HTTPClient(nil); client.Transport == nil {
		t.Fatal("HTTPClient(nil) has no transport")
	}
}

func TestRecordHTTPRouteSetsTheRouteOnlyWhenKnown(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := tracesdk.NewTracerProvider(tracesdk.WithSpanProcessor(recorder))
	t.Cleanup(func() { _ = provider.Shutdown(context.Background()) })
	for _, route := range []string{"GET /v1/battles/{id}", ""} {
		ctx, span := provider.Tracer("test").Start(context.Background(), "request")
		RecordHTTPRoute(ctx, route)
		span.End()
		ended := recorder.Ended()
		var recorded []string
		for _, attribute := range ended[len(ended)-1].Attributes() {
			if attribute.Key == "http.route" {
				recorded = append(recorded, attribute.Value.AsString())
			}
		}
		want := []string{route}
		if route == "" {
			want = nil
		}
		if !slices.Equal(recorded, want) {
			t.Fatalf("route %q recorded %q", route, recorded)
		}
	}
	RecordHTTPRoute(context.Background(), "GET /v1/battles/{id}") // no span: must not panic
}

// recordSpans installs a tracer provider that samples nothing by ratio, so any recorded
// span was kept by an always-sample rule.
func recordSpans(t *testing.T, alwaysSample func(tracesdk.SamplingParameters) bool) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := tracesdk.NewTracerProvider(tracesdk.WithSpanProcessor(recorder),
		tracesdk.WithSampler(decisionSampler{alwaysSample: alwaysSample, fallback: tracesdk.ParentBased(tracesdk.NeverSample())}))
	previous, previousPropagator := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		otel.SetTextMapPropagator(previousPropagator)
		_ = provider.Shutdown(context.Background())
	})
	return recorder
}

func TestQueuedWorkIsARootLinkedToTheQueuingRequest(t *testing.T) {
	recorder := recordSpans(t, func(span tracesdk.SamplingParameters) bool { return span.Name == "work" })
	// The queuing request was not sampled (flags 00).
	queued := "00-0102030405060708090a0b0c0d0e0f10-0102030405060708-00"
	ctx, work := StartQueuedWork(context.Background(), "work", queued, "", attribute.String("job_id", "j"))
	_, step := StartSpan(ctx, "step")
	EndSpan(step, errors.New("step failed"))
	_, database := StartDatabaseSpan(ctx, "claim")
	database.End()
	work.End()
	_, unlinked := StartQueuedWork(context.Background(), "work", "", "")
	unlinked.End()
	_, dropped := StartQueuedWork(context.Background(), "other work", queued, "")
	dropped.End()

	spans := recorder.Ended()
	if len(spans) != 4 {
		t.Fatalf("recorded %d spans; want 4", len(spans))
	}
	stepSpan, databaseSpan, workSpan, unlinkedSpan := spans[0], spans[1], spans[2], spans[3]
	if workSpan.Name() != "work" || workSpan.SpanKind() != trace.SpanKindConsumer || workSpan.Parent().IsValid() || !slices.Contains(workSpan.Attributes(), attribute.String("job_id", "j")) {
		t.Fatalf("work span name=%q kind=%v parent=%v attributes=%v", workSpan.Name(), workSpan.SpanKind(), workSpan.Parent(), workSpan.Attributes())
	}
	links := workSpan.Links()
	if len(links) != 1 || links[0].SpanContext.TraceID().String() != "0102030405060708090a0b0c0d0e0f10" || links[0].SpanContext.SpanID().String() != "0102030405060708" {
		t.Fatalf("work links = %#v", links)
	}
	if workSpan.SpanContext().TraceID() == links[0].SpanContext.TraceID() {
		t.Fatal("the work reused the queuing request's trace")
	}
	for _, child := range []tracesdk.ReadOnlySpan{stepSpan, databaseSpan} {
		if child.Parent().SpanID() != workSpan.SpanContext().SpanID() {
			t.Fatalf("%s is not a child of the work span", child.Name())
		}
	}
	if stepSpan.Status().Code != codes.Error || len(stepSpan.Events()) == 0 {
		t.Fatalf("step error status=%v events=%d", stepSpan.Status(), len(stepSpan.Events()))
	}
	if databaseSpan.SpanKind() != trace.SpanKindClient || databaseSpan.Name() != "postgresql.claim" {
		t.Fatalf("database span kind=%v name=%q", databaseSpan.SpanKind(), databaseSpan.Name())
	}
	if len(unlinkedSpan.Links()) != 0 {
		t.Fatal("work without a queuing trace has a link")
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (function roundTripperFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}
