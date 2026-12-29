// Checks readable event messages preserve structured attributes and correlate the current
// trace without leaking across calls.

package logging

import (
	"fmt"
	"net"

	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/slogtest"
	"time"

	"go.opentelemetry.io/otel/trace"
)

func decodeLogs(t *testing.T, data []byte) []map[string]any {
	t.Helper()
	var rows []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var row map[string]any
		{
			err := json.Unmarshal(line, &row)
			if err != nil {
				t.Fatal(err)
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func TestHandlerPreservesStructuredLogging(t *testing.T) {
	var output bytes.Buffer
	handler := NewHandler(slog.NewJSONHandler(&output, nil), testMessages)
	{
		err := slogtest.TestHandler(handler, func() []map[string]any { return decodeLogs(t, output.Bytes()) })
		if err != nil {
			t.Fatal(err)
		}
	}
}

// testMessages stands in for an application's message list.
var testMessages = Messages{
	Titles: map[string]string{"job_started": "Job started; reading input", "retry_scheduled": "Request failed; retrying"},
	Fields: []Field{{"job_id", "job"}, {"attempt", "attempt"}, {"status", "HTTP status"}, {"retry_in", "retry in"}, {"error", "error"}},
}

func TestReadableMessages(t *testing.T) {
	for _, tc := range []struct {
		event string
		attrs []any
		want  string
	}{
		// Fields follow the list's order, not the caller's.
		{
			"retry_scheduled",
			[]any{"error", errors.New("connection refused"), "retry_in", time.Second, "attempt", 3},
			"[api] Request failed; retrying; job: job-1; attempt: 3; retry in: 1s; error: connection refused",
		},
		{"job_started", []any{"attempt", nil, "error", ""}, "[api] Job started; reading input; job: job-1"},
		{"new_event_seen", []any{"prompt", "PRIVATE-PROMPT"}, "[api] New event seen; job: job-1"},
	} {
		t.Run(tc.event, func(t *testing.T) {
			var output bytes.Buffer
			logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil), testMessages)).With("service", "api", "job_id", "job-1")
			logger.Info(tc.event, tc.attrs...)
			row := decodeLogs(t, output.Bytes())[0]
			if row["msg"] != tc.want || row["event"] != tc.event || row["service"] != "api" {
				t.Fatalf("logged %v, want message %q", row, tc.want)
			}
			if _, ok := row["trace_id"]; ok {
				t.Fatal("invented trace ID")
			}
		})
	}
}

func TestHandlerCorrelatesActiveSpanWithoutLeakingAcrossCalls(t *testing.T) {
	span := trace.NewSpanContext(trace.SpanContextConfig{TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}, TraceFlags: trace.FlagsSampled})
	ctx := trace.ContextWithSpanContext(context.Background(), span)
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil), testMessages)).With("service", "api")
	logger.WithGroup("details").With("status", 200).InfoContext(ctx, "http_request_completed", "path", "/v1/jobs")
	logger.Info("database_connected")
	rows := decodeLogs(t, output.Bytes())
	if rows[0]["trace_id"] != span.TraceID().String() || rows[0]["span_id"] != span.SpanID().String() || rows[0]["event"] != "http_request_completed" {
		t.Fatal(rows[0])
	}
	if rows[0]["details"].(map[string]any)["status"] != float64(200) {
		t.Fatal(rows[0])
	}
	{
		_, ok := rows[1]["trace_id"]
		if ok {
			t.Fatal("trace leaked into unrelated log", rows[1])
		}
	}
}

func TestHandlerPreservesFreeTextAndSiblingAttributes(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil), testMessages))
	a := logger.With("job_id", "a")
	b := logger.With("job_id", "b")
	a.Info("job_paused")
	b.Info("job_paused")
	logger.Info("already readable_error text")
	rows := decodeLogs(t, output.Bytes())
	if !strings.Contains(rows[0]["msg"].(string), "job: a") || !strings.Contains(rows[1]["msg"].(string), "job: b") {
		t.Fatal(rows)
	}
	if rows[2]["msg"] != "already readable_error text" || rows[2]["event"] != nil {
		t.Fatal(rows[2])
	}
}

type countingValue struct{ calls *int }

func (v countingValue) LogValue() slog.Value { *v.calls++; return slog.IntValue(*v.calls) }

func TestHandlerResolvesValuesOnce(t *testing.T) {
	calls := 0
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil), testMessages)).With(slog.Group("", "attempt", countingValue{&calls}))
	logger.Info("database_connect_retry", "status", countingValue{&calls})
	logger.Info("database_connect_retry")
	rows := decodeLogs(t, output.Bytes())
	if calls != 2 || rows[0]["attempt"] != float64(1) || rows[0]["status"] != float64(2) || rows[1]["attempt"] != float64(1) {
		t.Fatal("values evaluated more than once", calls, rows)
	}
	if !strings.Contains(rows[0]["msg"].(string), "attempt: 1") || !strings.Contains(rows[0]["msg"].(string), "HTTP status: 2") {
		t.Fatal("summary and fields disagree", rows[0])
	}
}

func TestHandlerRedactsErrorValuesUnderAnyKey(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(NewHandler(slog.NewJSONHandler(&output, nil), testMessages))
	dial := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.0.0.5"), Port: 5432}, Err: errors.New("connect: connection refused")}
	logger.With("cause", dial).Error("database_connect_retry", "error", fmt.Errorf("ping: %w", dial), slog.Group("detail", "inner", dial), "plain", "kept")
	got := output.String()
	if strings.Contains(got, "10.0.0.5") {
		t.Fatalf("log leaked the address: %s", got)
	}
	for _, want := range []string{
		`"error":"ping: dial tcp: connect: connection refused"`,
		`"cause":"dial tcp: connect: connection refused"`,
		`"inner":"dial tcp: connect: connection refused"`,
		`"plain":"kept"`,
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("log %s lacks %s", got, want)
		}
	}
}

func TestHandlerLogsTypedNilErrorsWithoutPanicking(t *testing.T) {
	var output bytes.Buffer
	var operation *net.OpError
	slog.New(NewHandler(slog.NewJSONHandler(&output, nil), testMessages)).Error("database_connect_retry", "error", operation)
	if !strings.Contains(output.String(), `"error":"<nil>"`) {
		t.Fatalf("typed-nil error logged as %s", output.String())
	}
}
