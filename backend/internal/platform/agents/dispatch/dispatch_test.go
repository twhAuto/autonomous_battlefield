// Checks worker authentication, the operator's switch, and the reports on finished jobs.

package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

var errDatabase = errors.New("database down")

type fakeDecisions struct {
	claim                          func(context.Context, Worker) (Job, error)
	accepted                       bool
	acceptedErr, failErr, usageErr error
	failures, usage                int
	workers                        []Worker
}

func (q *fakeDecisions) Claim(ctx context.Context, worker Worker) (Job, error) {
	q.workers = append(q.workers, worker)
	if q.claim == nil {
		return Job{}, ErrNoJob
	}
	return q.claim(ctx, worker)
}

func (q *fakeDecisions) Fail(context.Context, string, string, agents.Usage, map[string]any) error {
	q.failures++
	return q.failErr
}

func (q *fakeDecisions) Accepted(context.Context, string) (bool, error) {
	return q.accepted, q.acceptedErr
}

func (q *fakeDecisions) RecordUsage(context.Context, string, agents.Usage, map[string]any) error {
	q.usage++
	return q.usageErr
}

type fakeGenerations struct {
	job       Job
	claimErr  error
	finishErr error
	claims    int
}

func (q *fakeGenerations) Claim(context.Context, Worker) (Job, error) {
	q.claims++
	return q.job, q.claimErr
}

func (q *fakeGenerations) Finish(_ context.Context, requestID, _ string, _ agents.Usage, _ map[string]any) (bool, error) {
	return requestID == q.job.RequestID, q.finishErr
}

func job(id string) Job {
	return Job{RequestID: id, ExpiresAt: time.Now().Add(time.Minute), Claim: map[string]any{"profileId": "profile"}, LogAttributes: []any{"topic", "weather"}}
}

func always(value Job, err error) func(context.Context, Worker) (Job, error) {
	return func(context.Context, Worker) (Job, error) { return value, err }
}

func testConfig(decisions *fakeDecisions, generations *fakeGenerations) Config {
	return Config{
		CapabilitySecret: "signing-secret",
		WorkerSecret:     "worker-secret",
		Enabled:          func(context.Context) (bool, error) { return true, nil },
		Decisions:        DecisionJobs{Name: "answer", Queue: decisions},
		Generations:      GenerationJobs{Name: "write", TokenPrefix: "write:", Queue: generations},
		Logger:           slog.New(slog.DiscardHandler),
	}
}

func testServer(t *testing.T, config Config) *Server {
	t.Helper()
	server, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func workerRequest(method, path, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer worker-secret")
	return request
}

func serve(server *Server, request *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}

func TestNewRequiresTheSwitchAndBothJobTypes(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"switch":            func(c *Config) { c.Enabled = nil },
		"decision name":     func(c *Config) { c.Decisions.Name = "" },
		"decision queue":    func(c *Config) { c.Decisions.Queue = nil },
		"generation name":   func(c *Config) { c.Generations.Name = "" },
		"generation prefix": func(c *Config) { c.Generations.TokenPrefix = "" },
		"generation queue":  func(c *Config) { c.Generations.Queue = nil },
	} {
		config := testConfig(&fakeDecisions{}, &fakeGenerations{})
		change(&config)
		if _, err := New(config); err == nil {
			t.Errorf("started without the %s", name)
		}
	}
	config := testConfig(&fakeDecisions{}, &fakeGenerations{})
	config.Logger = nil
	if testServer(t, config).config.Logger == nil {
		t.Error("no default logger")
	}
}

func TestWorkerAuthenticationNeverFallsBackToTheCapabilitySecret(t *testing.T) {
	for _, workerSecret := range []string{"", "signing-secret", "worker-secret"} {
		config := testConfig(&fakeDecisions{}, &fakeGenerations{})
		config.WorkerSecret = workerSecret
		server := testServer(t, config)
		for _, provided := range []string{"", "Bearer ", "Bearer signing-secret", "worker-secret", "Bearer worker-secret"} {
			request := httptest.NewRequest(http.MethodGet, "/enabled", nil)
			request.Header.Set("Authorization", provided)
			want := http.StatusUnauthorized
			if workerSecret == "worker-secret" && provided == "Bearer worker-secret" {
				want = http.StatusNoContent
			}
			if response := serve(server, request); response.Code != want {
				t.Errorf("configured %q, provided %q: status %d, want %d", workerSecret, provided, response.Code, want)
			}
		}
	}
}

func TestEveryRouteRequiresTheWorkerSecret(t *testing.T) {
	decisions, generations := &fakeDecisions{accepted: true}, &fakeGenerations{}
	server := testServer(t, testConfig(decisions, generations))
	for _, route := range []string{"GET /enabled", "POST /claim", "POST /fail", "POST /usage", "POST /generation-finish"} {
		method, path, _ := strings.Cut(route, " ")
		if response := serve(server, httptest.NewRequest(method, path, strings.NewReader(claimBody))); response.Code != http.StatusUnauthorized {
			t.Errorf("%s without a secret: status %d", route, response.Code)
		}
	}
	if len(decisions.workers)+decisions.failures+decisions.usage+generations.claims != 0 {
		t.Fatal("an unauthenticated request reached a queue")
	}
}

func TestEnabledFollowsTheOperatorsSwitch(t *testing.T) {
	for name, tc := range map[string]struct {
		enabled bool
		err     error
		status  int
	}{
		"read fails": {true, errDatabase, http.StatusServiceUnavailable},
		"off":        {false, nil, http.StatusServiceUnavailable},
		"on":         {true, nil, http.StatusNoContent},
	} {
		config := testConfig(&fakeDecisions{}, &fakeGenerations{})
		config.Enabled = func(context.Context) (bool, error) { return tc.enabled, tc.err }
		if response := serve(testServer(t, config), workerRequest(http.MethodGet, "/enabled", "")); response.Code != tc.status {
			t.Errorf("%s: status %d, want %d", name, response.Code, tc.status)
		}
	}
}

func TestReports(t *testing.T) {
	const report = `{"requestId":"request","category":"provider","usage":{"requests":1}}`
	for name, tc := range map[string]struct {
		decisions  *fakeDecisions
		finishErr  error
		path, body string
		status     int
		recorded   int
	}{
		"failure":                      {&fakeDecisions{}, nil, "/fail", report, http.StatusNoContent, 1},
		"failure not stored":           {&fakeDecisions{failErr: errDatabase}, nil, "/fail", report, http.StatusInternalServerError, 1},
		"failure without a request ID": {&fakeDecisions{}, nil, "/fail", `{}`, http.StatusBadRequest, 0},
		"unreadable failure":           {&fakeDecisions{}, nil, "/fail", `bad`, http.StatusBadRequest, 0},
		"usage":                        {&fakeDecisions{accepted: true}, nil, "/usage", report, http.StatusNoContent, 1},
		"usage without an answer":      {&fakeDecisions{}, nil, "/usage", report, http.StatusConflict, 0},
		"usage of an unknown job":      {&fakeDecisions{acceptedErr: errDatabase}, nil, "/usage", report, http.StatusInternalServerError, 0},
		"usage not stored":             {&fakeDecisions{accepted: true, usageErr: errDatabase}, nil, "/usage", report, http.StatusInternalServerError, 1},
		"usage without a request ID":   {&fakeDecisions{accepted: true}, nil, "/usage", `{}`, http.StatusBadRequest, 0},
		"generation":                   {&fakeDecisions{}, nil, "/generation-finish", `{"requestId":"text"}`, http.StatusNoContent, 0},
		"generation already closed":    {&fakeDecisions{}, nil, "/generation-finish", `{"requestId":"other"}`, http.StatusConflict, 0},
		"generation not stored":        {&fakeDecisions{}, errDatabase, "/generation-finish", `{"requestId":"text"}`, http.StatusInternalServerError, 0},
		"unreadable generation":        {&fakeDecisions{}, nil, "/generation-finish", `{`, http.StatusBadRequest, 0},
	} {
		server := testServer(t, testConfig(tc.decisions, &fakeGenerations{job: job("text"), finishErr: tc.finishErr}))
		response := serve(server, workerRequest(http.MethodPost, tc.path, tc.body))
		if response.Code != tc.status || tc.decisions.failures+tc.decisions.usage != tc.recorded {
			t.Errorf("%s: status %d, want %d; %d failures and %d usages", name, response.Code, tc.status, tc.decisions.failures, tc.decisions.usage)
		}
		if strings.Contains(response.Body.String(), errDatabase.Error()) {
			t.Errorf("%s: leaked %q", name, response.Body.String())
		}
	}
}

func TestReportsAreLogged(t *testing.T) {
	var logs bytes.Buffer
	config := testConfig(&fakeDecisions{accepted: true}, &fakeGenerations{})
	config.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	server := testServer(t, config)
	outcome := strings.Repeat("x", 200)
	serve(server, workerRequest(http.MethodPost, "/fail", `{"requestId":"request","category":"provider","metadata":{"runnerOutcome":"`+outcome+`"}}`))
	serve(server, workerRequest(http.MethodPost, "/usage", `{"requestId":"request","usage":{"inputTokens":7}}`))
	for _, expected := range []string{`"msg":"decision_runner_failed"`, `"error_category":"provider"`, `"runner_outcome":"` + outcome[:128] + `"`, `"msg":"decision_usage_recorded"`, `"input_tokens":7`} {
		if !strings.Contains(logs.String(), expected) {
			t.Errorf("logs lack %s: %s", expected, logs.String())
		}
	}
	if strings.Contains(logs.String(), outcome[:129]) {
		t.Error("the runner's outcome is not cut at 128 bytes")
	}
}
