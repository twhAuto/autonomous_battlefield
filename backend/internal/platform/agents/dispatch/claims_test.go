// Checks which queue a claim reads, how long it waits, and what the worker receives.

package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

const claimBody = `{"protocolVersion":2,"workerId":"worker","taskTypes":["answer","write"],"profileIds":["profile"]}`

// claimWith sets fields of a valid claim: the last value of a repeated field counts.
func claimWith(fields string) string {
	return strings.TrimSuffix(claimBody, "}") + "," + fields + "}"
}

func claimRequest(body string) *http.Request { return workerRequest(http.MethodPost, "/claim", body) }

func TestClaimReturnsTheTaskWithATokenForIt(t *testing.T) {
	var logs bytes.Buffer
	stored := task("request", "write")
	claimed := time.Now().UTC().Truncate(time.Second)
	stored.ExpiresAt, stored.CreatedAt, stored.ClaimedAt = claimed.Add(time.Minute), claimed.Add(-time.Second), &claimed
	stored.ModelIdentifier, stored.ReasoningEffort, stored.Input = "deep", "high", json.RawMessage(`{"topic":"weather"}`)
	stored.Traceparent, stored.Tracestate = "parent", "state"
	config := testConfig(&fakeQueue{}, &fakeQueue{claim: always(stored, nil)})
	config.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	response := serve(testServer(t, config), claimRequest(claimBody))
	var claim agents.Claim
	if err := json.Unmarshal(response.Body.Bytes(), &claim); err != nil || response.Code != http.StatusOK {
		t.Fatalf("status %d, %v", response.Code, err)
	}
	token := claim.CapabilityToken
	claim.CapabilityToken = ""
	want := agents.Claim{
		RequestID: "request", TaskType: "write", ExecutionDeadline: stored.ExpiresAt, ProfileID: "profile", ModelIdentifier: "deep", ReasoningEffort: "high",
		Input: stored.Input, Traceparent: "parent", Tracestate: "state", CreatedAt: stored.CreatedAt, ClaimedAt: &claimed,
	}
	if !reflect.DeepEqual(claim, want) {
		t.Fatalf("claim %+v, want %+v", claim, want)
	}
	if grant, err := capability.Verify("signing-secret", token, time.Now()); err != nil || grant != (capability.Grant{TaskType: "write", RequestID: "request"}) {
		t.Fatalf("token for %+v (%v)", grant, err)
	}
	if _, err := capability.Verify("signing-secret", token, claim.ExecutionDeadline); err == nil {
		t.Fatal("the token outlives the run")
	}
	if _, err := capability.Verify("worker-secret", token, time.Now()); err == nil {
		t.Fatal("the worker secret verifies the token")
	}
	if !strings.Contains(logs.String(), `"msg":"agent_task_claimed","worker_id":"worker","request_id":"request","task_type":"write","profile_id":"profile"`) || strings.Contains(logs.String(), token) {
		t.Fatalf("logs = %s", logs.String())
	}
}

func TestClaimPassesTheWorkerToTheQueue(t *testing.T) {
	for fields, want := range map[string]tasks.Worker{
		`"waitSeconds":0`: {ID: "worker", Types: []string{"answer", "write"}, ProfileIDs: []string{"profile"}},
		`"profileIds":["profile","profile"," second ","  ","` + strings.Repeat("p", 129) + `"]`: {ID: "worker", Types: []string{"answer", "write"}, ProfileIDs: []string{"profile", "second"}},
		`"taskTypes":[" write ","write","unheard-of"]`:                                          {ID: "worker", Types: []string{"write", "unheard-of"}, ProfileIDs: []string{"profile"}},
	} {
		others := &fakeQueue{}
		response := serve(testServer(t, testConfig(&fakeQueue{}, others)), claimRequest(claimWith(fields)))
		if response.Code != http.StatusNoContent || len(others.workers) != 1 || !reflect.DeepEqual(others.workers[0], want) {
			t.Errorf("%.60s: status %d, workers %+v, want %+v", fields, response.Code, others.workers, want)
		}
	}
}

func TestClaimRefusesInvalidRequests(t *testing.T) {
	names := make([]string, maxNames+1)
	for i := range names {
		names[i] = fmt.Sprintf(`"p%d"`, i)
	}
	for body, status := range map[string]int{
		`bad`:                            http.StatusBadRequest,
		claimWith(`"workerId":""`):       http.StatusBadRequest,
		claimWith(`"taskTypes":[]`):      http.StatusBadRequest,
		claimWith(`"profileIds":[]`):     http.StatusBadRequest,
		claimWith(`"profileIds":[" "]`):  http.StatusBadRequest,
		claimWith(`"waitSeconds":21`):    http.StatusBadRequest,
		claimWith(`"waitSeconds":-1`):    http.StatusBadRequest,
		claimWith(`"protocolVersion":1`): http.StatusConflict,
		claimWith(`"protocolVersion":3`): http.StatusConflict,
		claimWith(`"profileIds":[` + strings.Join(names, ",") + `]`): http.StatusBadRequest,
		claimWith(`"workerId":"` + strings.Repeat("w", 5000) + `"`):  http.StatusBadRequest,
	} {
		decisions, others := &fakeQueue{}, &fakeQueue{}
		response := serve(testServer(t, testConfig(decisions, others)), claimRequest(body))
		if response.Code != status || len(decisions.workers)+len(others.workers) != 0 {
			t.Errorf("%.120s: status %d, want %d, with %d claims", body, response.Code, status, len(decisions.workers)+len(others.workers))
		}
	}
}

// A worker of the release before this protocol must be told to upgrade, not handed a task
// that it would misread.
func TestClaimRefusesWorkersOfTheEarlierProtocol(t *testing.T) {
	for _, body := range []string{
		`{"selectionVersion":1,"workerId":"old","leaseSeconds":185,"profileIds":["profile"],"jobTypes":["battle_decision","faction_background"],"waitSeconds":5}`,
		`{"workerId":"older","leaseSeconds":120,"profileIds":["profile"]}`,
	} {
		others := &fakeQueue{claim: always(task("request", "write"), nil)}
		response := serve(testServer(t, testConfig(&fakeQueue{}, others)), claimRequest(body))
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "worker upgrade required: task protocol 2") || len(others.workers) != 0 {
			t.Errorf("%s: status %d %s", body, response.Code, response.Body.String())
		}
	}
}

func TestClaimChoosesTheQueue(t *testing.T) {
	decision, other, none := always(task("decision", "answer"), nil), always(task("other", "write"), nil), always(tasks.Record{}, tasks.ErrNone)
	for name, tc := range map[string]struct {
		types           string
		decision, other claimFunc
		status          int
		requestID       string
		otherClaims     int
	}{
		"decisions come first":          {`["write","answer"]`, decision, other, http.StatusOK, "decision", 0},
		"other when no decision waits":  {`["answer","write"]`, none, other, http.StatusOK, "other", 1},
		"worker runs no decisions":      {`["write"]`, decision, other, http.StatusOK, "other", 1},
		"both empty":                    {`["answer","write"]`, none, none, http.StatusNoContent, "", 1},
		"decision queue fails":          {`["answer","write"]`, always(tasks.Record{}, errDatabase), other, http.StatusInternalServerError, "", 0},
		"other queue fails":             {`["answer","write"]`, none, always(tasks.Record{}, errDatabase), http.StatusInternalServerError, "", 1},
		"task without a deadline":       {`["write"]`, none, always(tasks.Record{ID: "other", Type: "write"}, nil), http.StatusServiceUnavailable, "", 1},
		"task without an ID or a token": {`["write"]`, none, always(task("", "write"), nil), http.StatusServiceUnavailable, "", 1},
	} {
		others := &fakeQueue{claim: tc.other}
		response := serve(testServer(t, testConfig(&fakeQueue{claim: tc.decision}, others)), claimRequest(claimWith(`"taskTypes":`+tc.types)))
		if response.Code != tc.status || len(others.workers) != tc.otherClaims || (tc.requestID != "" && !strings.Contains(response.Body.String(), `"requestId":"`+tc.requestID+`"`)) {
			t.Errorf("%s: status %d, %d other claims, %s", name, response.Code, len(others.workers), response.Body.String())
		}
		if strings.Contains(response.Body.String(), errDatabase.Error()) {
			t.Errorf("%s: leaked %q", name, response.Body.String())
		}
	}
}

// A long poll must wake for a task of either queue.
func TestLongPollWakesWhenATaskArrives(t *testing.T) {
	polls, answers := make(chan struct{}), make(chan error)
	others := &fakeQueue{claim: func(context.Context, tasks.Worker) (tasks.Record, error) {
		polls <- struct{}{}
		return task("request", "write"), <-answers
	}}
	server := testServer(t, testConfig(&fakeQueue{}, others))
	response, done := httptest.NewRecorder(), make(chan struct{})
	go func() {
		server.Handler().ServeHTTP(response, claimRequest(claimWith(`"waitSeconds":20`)))
		close(done)
	}()
	poll := func() {
		t.Helper()
		select {
		case <-polls:
		case <-time.After(5 * time.Second):
			t.Fatal("the claim did not read the queue again")
		}
	}
	poll()
	server.NotifyTaskReady() // arrives while the queue is being read, so it must not be lost
	answers <- tasks.ErrNone
	poll()
	answers <- tasks.ErrNone // woken without a task, so it keeps waiting
	select {
	case <-done:
		t.Fatal("a notification without a task ended the long poll")
	case <-time.After(10 * time.Millisecond):
	}
	server.NotifyTaskReady()
	poll()
	answers <- nil
	<-done
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"requestId":"request"`) {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
}

func TestLongPollEnds(t *testing.T) {
	server := testServer(t, testConfig(&fakeQueue{}, &fakeQueue{}))
	started := time.Now()
	if response := serve(server, claimRequest(claimWith(`"waitSeconds":1`))); response.Code != http.StatusNoContent || time.Since(started) < 900*time.Millisecond {
		t.Fatalf("timeout: status %d after %s", response.Code, time.Since(started))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started = time.Now()
	if response := serve(server, claimRequest(claimWith(`"waitSeconds":20`)).WithContext(ctx)); response.Code != http.StatusNoContent || time.Since(started) > 5*time.Second {
		t.Fatalf("worker gone: status %d after %s", response.Code, time.Since(started))
	}
}
