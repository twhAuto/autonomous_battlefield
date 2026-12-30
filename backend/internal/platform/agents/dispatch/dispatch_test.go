// Checks worker authentication, the operator's switch, and the reports on finished runs.

package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

var errDatabase = errors.New("database down")

type claimFunc func(context.Context, tasks.Worker) (tasks.Record, error)

type fakeQueue struct {
	claim     claimFunc
	finished  tasks.Record
	finishErr error
	workers   []tasks.Worker
	reports   []tasks.Report
}

func (q *fakeQueue) Claim(ctx context.Context, worker tasks.Worker) (tasks.Record, error) {
	q.workers = append(q.workers, worker)
	if q.claim == nil {
		return tasks.Record{}, tasks.ErrNone
	}
	return q.claim(ctx, worker)
}

func (q *fakeQueue) Finish(_ context.Context, _ string, report tasks.Report) (tasks.Record, error) {
	q.reports = append(q.reports, report)
	return q.finished, q.finishErr
}

func task(id, taskType string) tasks.Record {
	return tasks.Record{ID: id, Type: taskType, ProfileID: "profile", Runtime: "api", ExpiresAt: time.Now().Add(time.Minute)}
}

func always(record tasks.Record, err error) claimFunc {
	return func(context.Context, tasks.Worker) (tasks.Record, error) { return record, err }
}

func testConfig(decisions, others *fakeQueue) Config {
	return Config{
		CapabilitySecret: "signing-secret",
		WorkerSecret:     "worker-secret",
		Enabled:          func(context.Context) (bool, error) { return true, nil },
		Tasks:            others,
		Decisions:        decisions,
		DecisionType:     "answer",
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

func TestNewRequiresTheSwitchAndBothQueues(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"switch":         func(c *Config) { c.Enabled = nil },
		"task queue":     func(c *Config) { c.Tasks = nil },
		"decision queue": func(c *Config) { c.Decisions = nil },
		"decision type":  func(c *Config) { c.DecisionType = "" },
	} {
		config := testConfig(&fakeQueue{}, &fakeQueue{})
		change(&config)
		if _, err := New(config); err == nil {
			t.Errorf("started without the %s", name)
		}
	}
	config := testConfig(&fakeQueue{}, &fakeQueue{})
	config.Logger = nil
	if testServer(t, config).config.Logger == nil {
		t.Error("no default logger")
	}
}

func TestWorkerAuthenticationNeverFallsBackToTheCapabilitySecret(t *testing.T) {
	for _, workerSecret := range []string{"", "signing-secret", "worker-secret"} {
		config := testConfig(&fakeQueue{}, &fakeQueue{})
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
	decisions, others := &fakeQueue{}, &fakeQueue{}
	server := testServer(t, testConfig(decisions, others))
	for route, body := range map[string]string{"GET /enabled": "", "POST /claim": claimBody, "POST /finish": `{"requestId":"request","taskType":"write"}`} {
		method, path, _ := strings.Cut(route, " ")
		if response := serve(server, httptest.NewRequest(method, path, strings.NewReader(body))); response.Code != http.StatusUnauthorized {
			t.Errorf("%s without a secret: status %d", route, response.Code)
		}
	}
	if len(decisions.workers)+len(others.workers)+len(decisions.reports)+len(others.reports) != 0 {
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
		config := testConfig(&fakeQueue{}, &fakeQueue{})
		config.Enabled = func(context.Context) (bool, error) { return tc.enabled, tc.err }
		if response := serve(testServer(t, config), workerRequest(http.MethodGet, "/enabled", "")); response.Code != tc.status {
			t.Errorf("%s: status %d, want %d", name, response.Code, tc.status)
		}
	}
}

func TestFinishReportsToTheTasksQueue(t *testing.T) {
	succeeded := tasks.Record{Status: tasks.StatusSucceeded}
	failed := tasks.Record{Status: tasks.StatusFailed, ErrorCategory: tasks.CategoryNoSubmission}
	for name, tc := range map[string]struct {
		body               string
		finished           tasks.Record
		err                error
		status             int
		response           string
		decisions, reports int
	}{
		"accepted":             {`{"requestId":"request","taskType":"write"}`, succeeded, nil, http.StatusOK, `{"accepted":true}`, 0, 1},
		"no accepted answer":   {`{"requestId":"request","taskType":"write"}`, failed, nil, http.StatusOK, `{"accepted":false,"errorCategory":"no_submission"}`, 0, 1},
		"decision":             {`{"requestId":"request","taskType":"answer"}`, succeeded, nil, http.StatusOK, `{"accepted":true}`, 1, 0},
		"no such task":         {`{"requestId":"request","taskType":"write"}`, tasks.Record{}, tasks.ErrNotFound, http.StatusNotFound, "no such running task", 0, 1},
		"not stored":           {`{"requestId":"request","taskType":"write"}`, tasks.Record{}, errDatabase, http.StatusInternalServerError, "finish failed", 0, 1},
		"without a request ID": {`{"taskType":"write"}`, succeeded, nil, http.StatusBadRequest, "invalid request", 0, 0},
		"without a task type":  {`{"requestId":"request"}`, succeeded, nil, http.StatusBadRequest, "invalid request", 0, 0},
		"unreadable":           {`{`, succeeded, nil, http.StatusBadRequest, "invalid request", 0, 0},
	} {
		decisions, others := &fakeQueue{finished: tc.finished, finishErr: tc.err}, &fakeQueue{finished: tc.finished, finishErr: tc.err}
		response := serve(testServer(t, testConfig(decisions, others)), workerRequest(http.MethodPost, "/finish", tc.body))
		if response.Code != tc.status || strings.TrimSpace(response.Body.String()) != tc.response || len(decisions.reports) != tc.decisions || len(others.reports) != tc.reports {
			t.Errorf("%s: status %d %s with %d decision and %d other reports", name, response.Code, response.Body.String(), len(decisions.reports), len(others.reports))
		}
	}
}

func TestFinishStoresAndLogsTheReport(t *testing.T) {
	var logs bytes.Buffer
	queue := &fakeQueue{finished: tasks.Record{Status: tasks.StatusFailed, ErrorCategory: "provider"}}
	config := testConfig(&fakeQueue{}, queue)
	config.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	outcome := strings.Repeat("x", 200)
	serve(testServer(t, config), workerRequest(http.MethodPost, "/finish",
		`{"requestId":"request","taskType":"write","category":"provider","model":"deep","usage":{"inputTokens":7},"metadata":{"runnerOutcome":"`+outcome+`"}}`))
	want := []tasks.Report{{Category: "provider", Model: "deep", Usage: agents.Usage{InputTokens: 7}, Metadata: map[string]any{"runnerOutcome": outcome}}}
	if !reflect.DeepEqual(queue.reports, want) {
		t.Fatalf("reports %+v", queue.reports)
	}
	for _, expected := range []string{
		`"level":"WARN"`, `"msg":"agent_task_finished"`, `"task_type":"write"`, `"error_category":"provider"`, `"runner_outcome":"` + outcome[:128] + `"`, `"input_tokens":7`,
	} {
		if !strings.Contains(logs.String(), expected) {
			t.Errorf("logs lack %s: %s", expected, logs.String())
		}
	}
	if strings.Contains(logs.String(), outcome[:129]) {
		t.Error("the runner's outcome is not cut at 128 bytes")
	}
}
