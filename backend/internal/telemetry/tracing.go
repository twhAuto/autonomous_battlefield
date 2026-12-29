package telemetry

import (
	tracesdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// EngineProcessSpan names the root span of one battle attempt in the engine.
const EngineProcessSpan = "battlefield.engine.process"

// AlwaysSample keeps every battle-creation request and battle attempt: together with the
// AI decisions they are low volume and form the end-to-end battle trace.
func AlwaysSample(span tracesdk.SamplingParameters) bool {
	return span.Name == EngineProcessSpan || battleCreation(span)
}

// battleCreation matches the API server span for POST /v1/battles by the attributes
// otelhttp sets when the span starts.
func battleCreation(span tracesdk.SamplingParameters) bool {
	if span.Kind != trace.SpanKindServer {
		return false
	}
	var method, path string
	for _, a := range span.Attributes {
		switch a.Key {
		case "http.request.method":
			method = a.Value.AsString()
		case "url.path":
			path = a.Value.AsString()
		}
	}
	return method == "POST" && path == "/v1/battles"
}
