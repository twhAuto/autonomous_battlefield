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
	runtimes  []string
}

func (q *fakeQueue) Claim(ctx context.Context, worker tasks.Worker) (tasks.Record, error) {
	q.workers = append(q.workers, worker)
	if q.claim == nil {
		return tasks.Record{}, tasks.ErrNone
	}
	return q.claim(ctx, worker)
}

func (q *fakeQueue) Finish(_ context.Context, _, runtime string, report tasks.Report) (tasks.Record, error) {
	q.reports, q.runtimes = append(q.reports, report), append(q.runtimes, runtime)
	return q.finished, q.finishErr
}

func task(id, taskType string) tasks.Record {
	return tasks.Record{ID: id, Type: taskType, ProfileID: "profile", Runtime: "api", ExpiresAt: time.Now().Add(time.Minute)}
}

func always(record tasks.Record, err error) claimFunc {
	return func(context.Context, tasks.Worker) (tasks.Record, error) { return record, err }
}

func testConfig(queue *fakeQueue) Config {
	return Config{
		CapabilitySecret: "signing-secret",
		Placements:       []Placement{{Runtime: "api", Secrets: []string{"worker-secret"}}, {Runtime: "cli", Secrets: []string{"cli-secret", "earlier-cli-secret"}}},
		Enabled:          func(context.Context) (bool, error) { return true, nil },
		Tasks:            queue,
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

func routes(server *Server) *http.ServeMux {
	mux := http.NewServeMux()
	server.RegisterRoutes(mux)
	return mux
}

func serve(server *Server, request *http.Request) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	routes(server).ServeHTTP(response, request)
	return response
}

func TestNewRequiresTheSwitchAndAQueue(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"switch":                      func(c *Config) { c.Enabled = nil },
		"queue":                       func(c *Config) { c.Tasks = nil },
		"worker secrets":              func(c *Config) { c.Placements = []Placement{{Runtime: "api"}} },
		"a runtime":                   func(c *Config) { c.Placements[1].Runtime = "" },
		"a secret in an empty place":  func(c *Config) { c.Placements[1].Secrets[1] = "" },
		"a secret for each placement": func(c *Config) { c.Placements[1].Secrets[1] = "worker-secret" },
		"a secret apart from tokens":  func(c *Config) { c.Placements[1].Secrets[1] = c.CapabilitySecret },
	} {
		config := testConfig(&fakeQueue{})
		change(&config)
		if _, err := New(config); err == nil {
			t.Errorf("started without the %s", name)
		}
	}
	config := testConfig(&fakeQueue{})
	config.Logger = nil
	if testServer(t, config).config.Logger == nil {
		t.Error("no default logger")
	}
}

// The secret decides what a worker reaches, whatever the request says about the worker.
func TestTheSecretGivesTheWorkerItsRuntime(t *testing.T) {
	for provided, runtime := range map[string]string{
		"Bearer worker-secret": "api", "Bearer cli-secret": "cli", "Bearer earlier-cli-secret": "cli", " Bearer cli-secret ": "cli",
		"": "", "Bearer ": "", "worker-secret": "", "Bearer signing-secret": "", "Bearer worker-secret-": "", "Bearer worker-secre": "", "Bearer retired-secret": "",
	} {
		queue := &fakeQueue{finished: tasks.Record{Status: tasks.StatusSucceeded}}
		server := testServer(t, testConfig(queue))
		for route, body := range map[string]string{"/internal/agent/claim": claimWith(`"runtime":"api","workerId":"api"`), "/internal/agent/finish": `{"requestId":"request","taskType":"write"}`} {
			request := httptest.NewRequest(http.MethodPost, route, strings.NewReader(body))
			request.Header.Set("Authorization", provided)
			if response := serve(server, request); (response.Code == http.StatusUnauthorized) != (runtime == "") {
				t.Errorf("%s with %q: status %d", route, provided, response.Code)
			}
		}
		if runtime == "" {
			if len(queue.workers)+len(queue.reports) != 0 {
				t.Errorf("%q reached the queue", provided)
			}
			continue
		}
		if len(queue.workers) != 1 || queue.workers[0].Runtime != runtime || !reflect.DeepEqual(queue.runtimes, []string{runtime}) {
			t.Errorf("%q: workers %+v, report runtimes %v, want %s", provided, queue.workers, queue.runtimes, runtime)
		}
	}
}

// Without a secret of their own, the workers of a placement stay out.
func TestAPlacementWithoutSecretsAdmitsNobody(t *testing.T) {
	config := testConfig(&fakeQueue{})
	config.Placements[1].Secrets = nil
	server := testServer(t, config)
	for provided, want := range map[string]int{"Bearer worker-secret": http.StatusNoContent, "Bearer cli-secret": http.StatusUnauthorized, "Bearer ": http.StatusUnauthorized} {
		request := httptest.NewRequest(http.MethodGet, "/internal/agent/enabled", nil)
		request.Header.Set("Authorization", provided)
		if response := serve(server, request); response.Code != want {
			t.Errorf("%q: status %d, want %d", provided, response.Code, want)
		}
	}
}

func TestEveryRouteRequiresTheWorkerSecret(t *testing.T) {
	queue := &fakeQueue{}
	server := testServer(t, testConfig(queue))
	for route, body := range map[string]string{"GET /internal/agent/enabled": "", "POST /internal/agent/claim": claimBody, "POST /internal/agent/finish": `{"requestId":"request","taskType":"write"}`} {
		method, path, _ := strings.Cut(route, " ")
		if response := serve(server, httptest.NewRequest(method, path, strings.NewReader(body))); response.Code != http.StatusUnauthorized {
			t.Errorf("%s without a secret: status %d", route, response.Code)
		}
	}
	if len(queue.workers)+len(queue.reports) != 0 {
		t.Fatal("an unauthenticated request reached the queue")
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
		config := testConfig(&fakeQueue{})
		config.Enabled = func(context.Context) (bool, error) { return tc.enabled, tc.err }
		if response := serve(testServer(t, config), workerRequest(http.MethodGet, "/internal/agent/enabled", "")); response.Code != tc.status {
			t.Errorf("%s: status %d, want %d", name, response.Code, tc.status)
		}
	}
}

func TestFinishAnswersWithTheTaskAsItIsAfterwards(t *testing.T) {
	succeeded := tasks.Record{Status: tasks.StatusSucceeded}
	failed := tasks.Record{Status: tasks.StatusFailed, ErrorCategory: tasks.CategoryNoSubmission}
	const report = `{"requestId":"request","taskType":"write"}`
	for name, tc := range map[string]struct {
		body     string
		finished tasks.Record
		err      error
		status   int
		response string
		reports  int
	}{
		"accepted":             {report, succeeded, nil, http.StatusOK, `{"accepted":true}`, 1},
		"no accepted answer":   {report, failed, nil, http.StatusOK, `{"accepted":false,"errorCategory":"no_submission"}`, 1},
		"no such task":         {report, tasks.Record{}, tasks.ErrNotFound, http.StatusNotFound, "no such running task", 1},
		"not stored":           {report, tasks.Record{}, errDatabase, http.StatusInternalServerError, "finish failed", 1},
		"without a request ID": {`{"taskType":"write"}`, succeeded, nil, http.StatusBadRequest, "invalid request", 0},
		"without a task type":  {`{"requestId":"request"}`, succeeded, nil, http.StatusBadRequest, "invalid request", 0},
		"unreadable":           {`{`, succeeded, nil, http.StatusBadRequest, "invalid request", 0},
	} {
		queue := &fakeQueue{finished: tc.finished, finishErr: tc.err}
		response := serve(testServer(t, testConfig(queue)), workerRequest(http.MethodPost, "/internal/agent/finish", tc.body))
		if response.Code != tc.status || strings.TrimSpace(response.Body.String()) != tc.response || len(queue.reports) != tc.reports {
			t.Errorf("%s: status %d %s with %d reports", name, response.Code, response.Body.String(), len(queue.reports))
		}
	}
}

func TestFinishStoresAndLogsTheReport(t *testing.T) {
	var logs bytes.Buffer
	queue := &fakeQueue{finished: tasks.Record{Status: tasks.StatusFailed, ErrorCategory: "provider"}}
	config := testConfig(queue)
	config.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	outcome := strings.Repeat("x", 200)
	serve(testServer(t, config), workerRequest(http.MethodPost, "/internal/agent/finish",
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
