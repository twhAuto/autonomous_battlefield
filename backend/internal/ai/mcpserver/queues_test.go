// Checks what the dispatch API hands out for a battle decision and a background draft, and
// that each job's token opens only its own tools.

package mcpserver

import (
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/generation"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/dispatch"
)

const (
	battleClaim     = `{"selectionVersion":1,"workerId":"worker","leaseSeconds":5,"profileIds":["writer"],"jobTypes":["battle_decision"]}`
	backgroundClaim = `{"selectionVersion":1,"workerId":"worker","leaseSeconds":5,"profileIds":["writer"],"jobTypes":["faction_background"]}`
)

func dispatchRequest(t *testing.T, decisions *fakeRepository, drafts *generationRepo, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	server, err := dispatch.New(dispatch.Config{
		CapabilitySecret: "secret",
		WorkerSecret:     "worker-secret",
		Enabled:          decisions.AgentEnabled,
		Decisions:        DecisionJobs(decisions),
		Generations:      BackgroundJobs(drafts),
		Logger:           slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer worker-secret")
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	return response
}

// claimedJob returns the claim a worker receives.
func claimedJob(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var claim map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &claim); err != nil || response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	return claim
}

func testDraft() generation.Job {
	return generation.Job{ID: "draft", ProfileID: "writer", ExecutionSeconds: 45, ExpiresAt: time.Now().Add(time.Minute)}
}

// Workers of an earlier release read these claims, so their fields are a contract.
func TestClaimsCarryWhatWorkersRead(t *testing.T) {
	record := ai.DecisionRecord{
		ID: "decision", BattleID: "battle", FactionID: "red", TargetTick: 40, Attempt: 2,
		ProfileID: "writer", ModelIdentifier: "model", ReasoningEffort: "high", Traceparent: "parent", Tracestate: "state",
		Observation: ai.DecisionContext{FactionName: "Northwind", Background: "Old roots", Doctrine: "Defend"},
	}
	battle := claimedJob(t, dispatchRequest(t, &fakeRepository{record: record}, &generationRepo{}, "/claim", battleClaim))
	background := claimedJob(t, dispatchRequest(t, &fakeRepository{}, &generationRepo{job: testDraft()}, "/claim", backgroundClaim))
	for name, tc := range map[string]struct {
		claim, want map[string]any
		other       []string
	}{
		"battle decision": {battle, map[string]any{
			"requestId": "decision", "battleId": "battle", "factionId": "red", "targetTick": 40.0, "attempt": 2.0, "profileId": "writer", "modelIdentifier": "model",
			"reasoningEffort": "high", "traceparent": "parent", "tracestate": "state", "factionName": "Northwind", "background": "Old roots", "doctrine": "Defend",
		}, []string{"capabilityToken", "executionDeadline", "createdAt", "claimedAt"}},
		"faction background": {background, map[string]any{
			"requestId": "draft", "jobType": "faction_background", "profileId": "writer", "executionTimeoutSeconds": 45.0,
		}, []string{"capabilityToken", "executionDeadline"}},
	} {
		for field, want := range tc.want {
			if tc.claim[field] != want {
				t.Errorf("%s: %s = %v, want %v", name, field, tc.claim[field], want)
			}
		}
		fields := slices.Sorted(maps.Keys(tc.claim))
		if want := slices.Sorted(slices.Values(append(slices.Collect(maps.Keys(tc.want)), tc.other...))); !slices.Equal(fields, want) {
			t.Errorf("%s: fields %v, want %v", name, fields, want)
		}
	}
}

func TestClaimedTokensOpenOnlyTheirOwnTools(t *testing.T) {
	battle := claimedJob(t, dispatchRequest(t, &fakeRepository{record: ai.DecisionRecord{ID: "decision"}}, &generationRepo{}, "/claim", battleClaim))
	background := claimedJob(t, dispatchRequest(t, &fakeRepository{}, &generationRepo{job: testDraft()}, "/claim", backgroundClaim))
	tools := New(&fakeRepository{}, "secret", nil).WithGenerations(&generationRepo{})
	for name, tc := range map[string]struct {
		claim   map[string]any
		handler http.Handler
		opens   bool
	}{
		"decision token, battle tools":       {battle, tools.Handler(), true},
		"decision token, background tools":   {battle, tools.GenerationHandler(), false},
		"background token, background tools": {background, tools.GenerationHandler(), true},
		"background token, battle tools":     {background, tools.Handler(), false},
	} {
		request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{}`))
		request.Header.Set("Authorization", "Bearer "+tc.claim["capabilityToken"].(string))
		response := httptest.NewRecorder()
		tc.handler.ServeHTTP(response, request)
		if opens := response.Code != http.StatusUnauthorized; opens != tc.opens {
			t.Errorf("%s: status %d", name, response.Code)
		}
	}
}

// A worker that does not declare API model selection would ignore an API decision's
// frozen model, so it leases only CLI decisions.
func TestDecisionClaimsIncludeAPIOnlyForDeclaringWorkers(t *testing.T) {
	for body, includeAPI := range map[string]bool{
		battleClaim: false,
		strings.Replace(battleClaim, "{", `{"apiModelSelection":true,`, 1): true,
	} {
		repository := &fakeRepository{claimErr: ai.ErrNoDecision}
		response := dispatchRequest(t, repository, &generationRepo{}, "/claim", body)
		if response.Code != http.StatusNoContent || repository.claimedAPI != includeAPI || !slices.Equal(repository.claimedProfiles, []string{"writer"}) {
			t.Errorf("%s: status %d, API %t, profiles %v", body, response.Code, repository.claimedAPI, repository.claimedProfiles)
		}
	}
}

func TestClaimsWithoutAJob(t *testing.T) {
	down := errors.New("database down")
	for name, tc := range map[string]struct {
		decisions *fakeRepository
		drafts    *generationRepo
		body      string
		status    int
	}{
		"no decision":                 {&fakeRepository{claimErr: ai.ErrNoDecision}, &generationRepo{}, battleClaim, http.StatusNoContent},
		"decision query fails":        {&fakeRepository{claimErr: down}, &generationRepo{}, battleClaim, http.StatusInternalServerError},
		"decision without a deadline": {&fakeRepository{noDeadline: true, record: ai.DecisionRecord{ID: "decision"}}, &generationRepo{}, battleClaim, http.StatusServiceUnavailable},
		"no draft":                    {&fakeRepository{}, &generationRepo{fail: generation.ErrNotFound}, backgroundClaim, http.StatusNoContent},
		"draft query fails":           {&fakeRepository{}, &generationRepo{fail: down}, backgroundClaim, http.StatusInternalServerError},
	} {
		if response := dispatchRequest(t, tc.decisions, tc.drafts, "/claim", tc.body); response.Code != tc.status {
			t.Errorf("%s: status %d, want %d", name, response.Code, tc.status)
		}
	}
}

func TestUsageRequiresAcceptedPlan(t *testing.T) {
	for _, status := range []string{"running", "pending", "failed", "fallback", "accepted"} {
		repository := &fakeRepository{record: ai.DecisionRecord{ID: "decision", Status: status}}
		want, recorded := http.StatusConflict, 0
		if status == "accepted" {
			want, recorded = http.StatusNoContent, 1
		}
		if response := dispatchRequest(t, repository, &generationRepo{}, "/usage", `{"requestId":"decision"}`); response.Code != want || repository.usage != recorded {
			t.Errorf("%s decision: status %d, %d usages", status, response.Code, repository.usage)
		}
	}
	unknown := &fakeRepository{err: ai.ErrDecisionNotFound}
	if response := dispatchRequest(t, unknown, &generationRepo{}, "/usage", `{"requestId":"decision"}`); response.Code != http.StatusInternalServerError || unknown.usage != 0 {
		t.Errorf("unknown decision: status %d, %d usages", response.Code, unknown.usage)
	}
}

func TestOutcomesReachTheirRepository(t *testing.T) {
	repository, drafts := &fakeRepository{}, &generationRepo{job: testDraft()}
	for _, tc := range []struct {
		path, body       string
		status, failures int
		finished         bool
	}{
		{"/fail", `{"requestId":"decision","category":"provider"}`, http.StatusNoContent, 1, false},
		{"/generation-finish", `{"requestId":"draft"}`, http.StatusNoContent, 1, true},
		{"/generation-finish", `{"requestId":"other"}`, http.StatusConflict, 1, true},
	} {
		response := dispatchRequest(t, repository, drafts, tc.path, tc.body)
		if response.Code != tc.status || repository.failures != tc.failures || drafts.finished != tc.finished {
			t.Errorf("%s %s: status %d, %d failures, draft finished %t", tc.path, tc.body, response.Code, repository.failures, drafts.finished)
		}
	}
}
