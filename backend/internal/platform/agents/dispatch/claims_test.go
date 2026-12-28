// Checks which queue a claim reads, how long it waits, and what the worker receives.

package dispatch

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
)

const claimBody = `{"selectionVersion":1,"workerId":"worker","leaseSeconds":5,"profileIds":["profile"]}`

// claimWith adds fields to a valid claim.
func claimWith(fields string) string {
	return strings.TrimSuffix(claimBody, "}") + "," + fields + "}"
}

func TestClaimReturnsTheJobWithAScopedToken(t *testing.T) {
	var logs bytes.Buffer
	config := testConfig(&fakeDecisions{claim: always(job("request"), nil)}, &fakeGenerations{job: job("text")})
	config.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	server := testServer(t, config)
	for body, subject := range map[string]string{
		claimBody:                         "request",
		claimWith(`"jobTypes":["write"]`): "write:text",
	} {
		response := serve(server, workerRequest(http.MethodPost, "/claim", body))
		var claim struct {
			RequestID, CapabilityToken, ProfileID string
			ExecutionDeadline                     time.Time
		}
		if err := json.Unmarshal(response.Body.Bytes(), &claim); err != nil || response.Code != http.StatusOK {
			t.Fatalf("%s: status %d, %v", body, response.Code, err)
		}
		authorized, err := capability.Verify("signing-secret", claim.CapabilityToken, time.Now())
		if err != nil || authorized != subject || !strings.HasSuffix(subject, claim.RequestID) || claim.ProfileID != "profile" {
			t.Fatalf("%s: token for %q (%v), claim %+v", body, authorized, err, claim)
		}
		if _, err := capability.Verify("signing-secret", claim.CapabilityToken, claim.ExecutionDeadline); err == nil {
			t.Fatalf("%s: the token outlives the lease", body)
		}
		if _, err := capability.Verify("worker-secret", claim.CapabilityToken, time.Now()); err == nil {
			t.Fatalf("%s: the worker secret verifies the token", body)
		}
	}
	if !strings.Contains(logs.String(), `"msg":"decision_claimed","worker_id":"worker","request_id":"request","topic":"weather"`) {
		t.Fatalf("logs = %s", logs.String())
	}
}

func TestClaimPassesTheWorkerToTheQueue(t *testing.T) {
	for fields, want := range map[string]Worker{
		`"profileIds":["profile","profile"," second ","  "]`: {ID: "worker", ProfileIDs: []string{"profile", "second"}, Lease: 5 * time.Second},
		`"apiModelSelection":true`:                           {ID: "worker", ProfileIDs: []string{"profile"}, APIModelSelection: true, Lease: 5 * time.Second},
		`"leaseSeconds":0`:                                   {ID: "worker", ProfileIDs: []string{"profile"}, Lease: time.Second},
		`"leaseSeconds":9000`:                                {ID: "worker", ProfileIDs: []string{"profile"}, Lease: 5 * time.Minute},
	} {
		decisions := &fakeDecisions{}
		response := serve(testServer(t, testConfig(decisions, &fakeGenerations{})), workerRequest(http.MethodPost, "/claim", claimWith(fields)))
		if response.Code != http.StatusNoContent || len(decisions.workers) != 1 {
			t.Fatalf("%s: status %d after %d claims", fields, response.Code, len(decisions.workers))
		}
		got := decisions.workers[0]
		if got.ID != want.ID || !slices.Equal(got.ProfileIDs, want.ProfileIDs) || got.APIModelSelection != want.APIModelSelection || got.Lease != want.Lease {
			t.Errorf("%s: worker %+v, want %+v", fields, got, want)
		}
	}
}

func TestClaimRefusesInvalidRequests(t *testing.T) {
	for body, status := range map[string]int{
		`bad`: http.StatusBadRequest,
		`{"selectionVersion":1,"workerId":"","profileIds":["profile"]}`:             http.StatusBadRequest,
		`{"selectionVersion":1,"workerId":"worker","profileIds":[]}`:                http.StatusBadRequest,
		`{"selectionVersion":1,"workerId":"worker","profileIds":["  ",""]}`:         http.StatusBadRequest,
		claimWith(`"jobTypes":["shell"]`):                                           http.StatusBadRequest,
		claimWith(`"waitSeconds":21`):                                               http.StatusBadRequest,
		`{"workerId":"old-worker","profileIds":["profile"],"leaseSeconds":120}`:     http.StatusConflict,
		`{"selectionVersion":2,"workerId":"worker","profileIds":["profile"]}`:       http.StatusConflict,
		`{"workerId":"` + strings.Repeat("w", 5000) + `","profileIds":["profile"]}`: http.StatusBadRequest,
	} {
		decisions, generations := &fakeDecisions{}, &fakeGenerations{}
		response := serve(testServer(t, testConfig(decisions, generations)), workerRequest(http.MethodPost, "/claim", body))
		if response.Code != status || len(decisions.workers)+generations.claims != 0 {
			t.Errorf("%.80s: status %d, want %d, with %d claims", body, response.Code, status, len(decisions.workers)+generations.claims)
		}
	}
}

func TestClaimChoosesTheQueue(t *testing.T) {
	const both = `"jobTypes":["answer","write"]`
	ready, none := always(job("request"), nil), always(Job{}, ErrNoJob)
	for name, tc := range map[string]struct {
		fields      string
		decision    func(context.Context, Worker) (Job, error)
		generation  error
		status      int
		requestID   string
		generations int
	}{
		"no job type is a decision":         {`"jobTypes":[]`, ready, nil, http.StatusOK, "request", 0},
		"decisions come first":              {both, ready, nil, http.StatusOK, "request", 0},
		"generation when no decision waits": {both, none, nil, http.StatusOK, "text", 1},
		"generation only":                   {`"jobTypes":["write"]`, ready, nil, http.StatusOK, "text", 1},
		"both empty":                        {both, none, ErrNoJob, http.StatusNoContent, "", 1},
		"decision queue fails":              {both, always(Job{}, errDatabase), nil, http.StatusInternalServerError, "", 0},
		"generation queue fails":            {both, none, errDatabase, http.StatusInternalServerError, "", 1},
		"job without a deadline":            {both, always(Job{RequestID: "request"}, nil), nil, http.StatusServiceUnavailable, "", 0},
		"job without an ID":                 {both, always(job(""), nil), nil, http.StatusServiceUnavailable, "", 0},
	} {
		generations := &fakeGenerations{job: job("text"), claimErr: tc.generation}
		response := serve(testServer(t, testConfig(&fakeDecisions{claim: tc.decision}, generations)), workerRequest(http.MethodPost, "/claim", claimWith(tc.fields)))
		if response.Code != tc.status || generations.claims != tc.generations || (tc.requestID != "" && !strings.Contains(response.Body.String(), `"requestId":"`+tc.requestID+`"`)) {
			t.Errorf("%s: status %d, %d generation claims, %s", name, response.Code, generations.claims, response.Body.String())
		}
		if strings.Contains(response.Body.String(), errDatabase.Error()) {
			t.Errorf("%s: leaked %q", name, response.Body.String())
		}
	}
}

// A ready generation job must not wait behind an empty decision queue.
func TestReadyGenerationDoesNotWaitForDecisions(t *testing.T) {
	server := testServer(t, testConfig(&fakeDecisions{}, &fakeGenerations{job: job("text")}))
	started := time.Now()
	response := serve(server, workerRequest(http.MethodPost, "/claim", claimWith(`"jobTypes":["answer","write"],"waitSeconds":20`)))
	if response.Code != http.StatusOK || time.Since(started) > 5*time.Second {
		t.Fatalf("status %d after %s", response.Code, time.Since(started))
	}
}

func TestLongPollWakesWhenADecisionArrives(t *testing.T) {
	polls, answers := make(chan struct{}), make(chan error)
	decisions := &fakeDecisions{claim: func(context.Context, Worker) (Job, error) {
		polls <- struct{}{}
		return job("request"), <-answers
	}}
	server := testServer(t, testConfig(decisions, &fakeGenerations{claimErr: ErrNoJob}))
	response, done := httptest.NewRecorder(), make(chan struct{})
	go func() {
		server.Handler().ServeHTTP(response, workerRequest(http.MethodPost, "/claim", claimWith(`"jobTypes":["answer","write"],"waitSeconds":20`)))
		close(done)
	}()
	step := func(answer error) {
		t.Helper()
		select {
		case <-polls:
			answers <- answer
		case <-time.After(5 * time.Second):
			t.Fatal("the claim did not read the queue again")
		}
	}
	step(ErrNoJob) // before the generation queue
	<-polls        // the long poll has subscribed and reads the queue
	server.NotifyDecisionAvailable()
	answers <- ErrNoJob
	step(ErrNoJob) // woken without a job, so it keeps waiting
	select {
	case <-done:
		t.Fatal("a notification without a job ended the long poll")
	case <-time.After(10 * time.Millisecond):
	}
	server.NotifyDecisionAvailable()
	step(nil)
	<-done
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"requestId":"request"`) {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
}

func TestLongPollEnds(t *testing.T) {
	server := testServer(t, testConfig(&fakeDecisions{}, &fakeGenerations{claimErr: ErrNoJob}))
	started := time.Now()
	if response := serve(server, workerRequest(http.MethodPost, "/claim", claimWith(`"waitSeconds":1`))); response.Code != http.StatusNoContent || time.Since(started) < 900*time.Millisecond {
		t.Fatalf("timeout: status %d after %s", response.Code, time.Since(started))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started = time.Now()
	if response := serve(server, workerRequest(http.MethodPost, "/claim", claimWith(`"waitSeconds":20`)).WithContext(ctx)); response.Code != http.StatusNoContent || time.Since(started) > 5*time.Second {
		t.Fatalf("worker gone: status %d after %s", response.Code, time.Since(started))
	}
}
