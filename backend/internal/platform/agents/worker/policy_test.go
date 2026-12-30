package worker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPolicyDisablesRunningExecution(t *testing.T) {
	w := &Executor{MCPURL: "http://private/mcp", Secret: "worker-only", PolicyPolling: true, Client: &http.Client{Transport: agentRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/internal/agent/enabled" || r.Header.Get("Authorization") != "Bearer worker-only" {
			t.Error("incorrect policy authentication")
		}
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}}
	ctx, cancel := w.watchPolicy(context.Background())
	defer cancel()
	select {
	case <-ctx.Done():
	case <-time.After(4 * time.Second):
		t.Fatal("operator stop did not cancel worker")
	}
}

func TestPolicyCheckFailsClosed(t *testing.T) {
	enabled := agentRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	unreachable := agentRoundTrip(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})
	for name, w := range map[string]*Executor{
		"malformed gateway URL": {MCPURL: "http://bad host/mcp", Client: &http.Client{Transport: enabled}},
		"gateway unreachable":   {MCPURL: "http://private/mcp", Client: &http.Client{Transport: unreachable}},
	} {
		if w.policyEnabled(context.Background()) {
			t.Fatalf("%s: policy check reported enabled", name)
		}
	}
	if !(&Executor{MCPURL: "http://private/mcp", Client: &http.Client{Transport: enabled}}).policyEnabled(context.Background()) {
		t.Fatal("204 policy response was not treated as enabled")
	}
}
