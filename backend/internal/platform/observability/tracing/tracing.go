// Package tracing configures optional OpenTelemetry export and carries trace context
// through HTTP requests, database work, queued jobs and AI decisions. Recorded errors
// are redacted like log errors.
package tracing

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/redact"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const instrumentationName = "github.com/twhAuto/autonomous_battlefield/backend"

// Configure installs the trace propagator and, when an OTLP endpoint is set, an
// exporting tracer provider for service. AI decisions and the spans that alwaysSample,
// which may be nil, picks are always sampled; OTEL_TRACES_SAMPLER_ARG is the ratio for
// the rest. The returned function flushes and stops the provider.
func Configure(ctx context.Context, service string, alwaysSample func(tracesdk.SamplingParameters) bool) (func(context.Context) error, error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	if strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")) == "" && strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")) == "" {
		return func(context.Context) error { return nil }, nil
	}
	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	ratio := 0.1
	if raw := strings.TrimSpace(os.Getenv("OTEL_TRACES_SAMPLER_ARG")); raw != "" {
		parsed, parseErr := strconv.ParseFloat(raw, 64)
		if parseErr != nil || parsed < 0 || parsed > 1 {
			return nil, errors.New("OTEL_TRACES_SAMPLER_ARG must be between 0 and 1")
		}
		ratio = parsed
	}
	serviceResource, err := resource.New(ctx, resource.WithAttributes(
		attribute.String("service.name", service),
		attribute.String("deployment.environment", environment()),
	))
	if err != nil {
		return nil, err
	}
	provider := tracesdk.NewTracerProvider(
		tracesdk.WithBatcher(exporter, tracesdk.WithBatchTimeout(time.Second)),
		tracesdk.WithSampler(decisionSampler{alwaysSample: alwaysSample, fallback: tracesdk.ParentBased(tracesdk.TraceIDRatioBased(ratio))}),
		tracesdk.WithIDGenerator(decisionIDGenerator{}),
		tracesdk.WithResource(serviceResource),
	)
	otel.SetTracerProvider(provider)
	return provider.Shutdown, nil
}

func environment() string {
	if value := strings.TrimSpace(os.Getenv("BATTLEFIELD_ENVIRONMENT")); value != "" {
		return value
	}
	return "local"
}

func HTTPHandler(operation string, handler http.Handler) http.Handler {
	return otelhttp.NewHandler(handler, operation)
}

// RecordHTTPRoute sets the matched route pattern as http.route on the current server
// span. The HTTP instrumentation reads the pattern when the span starts, before any
// route has matched, so the router supplies it once known. An empty route is ignored.
func RecordHTTPRoute(ctx context.Context, route string) {
	if route == "" {
		return
	}
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("http.route", route))
}

func HTTPClient(base http.RoundTripper) *http.Client {
	if base == nil {
		base = http.DefaultTransport
	}
	return &http.Client{Transport: otelhttp.NewTransport(base)}
}

func TraceContext(ctx context.Context) (string, string) {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	return carrier.Get("traceparent"), carrier.Get("tracestate")
}

func ContextWithTrace(ctx context.Context, traceparent, tracestate string) context.Context {
	carrier := propagation.MapCarrier{"traceparent": traceparent, "tracestate": tracestate}
	return otel.GetTextMapPropagator().Extract(ctx, carrier)
}

// StartQueuedWork starts the trace of work taken from a queue: a new root linked to the
// request that queued it, whose trace context the queue stored. The work can outlive
// that request and is sampled on its own.
func StartQueuedWork(ctx context.Context, name, traceparent, tracestate string, attributes ...attribute.KeyValue) (context.Context, trace.Span) {
	options := []trace.SpanStartOption{trace.WithNewRoot(), trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(attributes...)}
	if queued := trace.SpanContextFromContext(ContextWithTrace(ctx, traceparent, tracestate)); queued.IsValid() {
		options = append(options, trace.WithLinks(trace.Link{SpanContext: queued}))
	}
	return otel.Tracer(instrumentationName).Start(ctx, name, options...)
}

// StartSpan starts an internal span under the current span.
func StartSpan(ctx context.Context, name string, attributes ...attribute.KeyValue) (context.Context, trace.Span) {
	return otel.Tracer(instrumentationName).Start(ctx, name, trace.WithAttributes(attributes...))
}

// EndSpan marks the span failed when err is non-nil, then ends it.
func EndSpan(span trace.Span, err error) {
	RecordError(span, err)
	span.End()
}

// RecordError marks the span failed with err's text, redacted like log errors so
// traces never carry database connection identities.
func RecordError(span trace.Span, err error) {
	if err == nil {
		return
	}
	text := redact.Error(err)
	span.RecordError(errors.New(text))
	span.SetStatus(codes.Error, text)
}

// StartDatabaseSpan records the operation name without capturing SQL text,
// arguments, observations, credentials, or other potentially sensitive data.
func StartDatabaseSpan(ctx context.Context, operation string) (context.Context, trace.Span) {
	return otel.Tracer(instrumentationName).Start(ctx, "postgresql."+operation,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("db.system", "postgresql"), attribute.String("db.operation.name", operation)),
	)
}
