// Checks how battle decisions, which have storage of their own, look to the dispatch API.

package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

var decisionWorker = tasks.Worker{ID: "worker", Types: []string{jobs.DecisionType}, ProfileIDs: []string{"writer"}}

func TestDecisionsAreOfferedAsTasks(t *testing.T) {
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	claimed, expiry := created.Add(time.Second), created.Add(time.Minute)
	repository := &fakeRepository{record: ai.DecisionRecord{
		ID: "decision", BattleID: "battle", FactionID: "red", TargetTick: 40, Attempt: 2, ProfileID: "writer", Runtime: "api", ModelIdentifier: "model",
		ReasoningEffort: "high", Traceparent: "parent", Tracestate: "state", CreatedAt: created, ClaimedAt: &claimed, LeaseExpiresAt: &expiry,
		Observation: ai.DecisionContext{FactionName: "Northwind", Background: "Old roots", Doctrine: "Defend"},
	}}
	task, err := DecisionQueue(repository, 3*time.Minute).Claim(context.Background(), decisionWorker)
	if err != nil {
		t.Fatal(err)
	}
	var input jobs.DecisionInput
	if err := json.Unmarshal(task.Input, &input); err != nil {
		t.Fatal(err)
	}
	if want := (jobs.DecisionInput{BattleID: "battle", Attempt: 2, FactionID: "red", TargetTick: 40, FactionName: "Northwind", Background: "Old roots", Doctrine: "Defend"}); input != want {
		t.Errorf("input %+v, want %+v", input, want)
	}
	task.Input = nil
	want := tasks.Record{
		ID: "decision", Type: "battle_decision", ProfileID: "writer", Runtime: "api", ModelIdentifier: "model", ReasoningEffort: "high",
		ExpiresAt: expiry, Traceparent: "parent", Tracestate: "state", CreatedAt: created, ClaimedAt: &claimed,
	}
	if !reflect.DeepEqual(task, want) {
		t.Errorf("task %+v, want %+v", task, want)
	}
	if !reflect.DeepEqual(repository.claimedProfiles, []string{"writer"}) || repository.claimedLease != 3*time.Minute+reportWindow {
		t.Errorf("claimed for %v with a lease of %s", repository.claimedProfiles, repository.claimedLease)
	}
}

// A run keeps the last seconds of its lease for the report. One claimed late ends with the
// lease, which counts from the decision's creation.
func TestDecisionRunEndsBeforeItsLease(t *testing.T) {
	claimed := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for lease, want := range map[time.Duration]time.Duration{65 * time.Second: time.Minute, 20 * time.Second: 20 * time.Second} {
		expiry := claimed.Add(lease)
		repository := &fakeRepository{record: ai.DecisionRecord{ID: "decision", ClaimedAt: &claimed, LeaseExpiresAt: &expiry}}
		if task, err := DecisionQueue(repository, time.Minute).Claim(context.Background(), decisionWorker); err != nil || !task.ExpiresAt.Equal(claimed.Add(want)) {
			t.Errorf("lease of %s: run ends at %s (%v)", lease, task.ExpiresAt, err)
		}
	}
	if task, err := DecisionQueue(&fakeRepository{}, time.Minute).Claim(context.Background(), decisionWorker); err != nil || !task.ExpiresAt.IsZero() {
		t.Errorf("decision without a lease: %+v %v", task, err)
	}
}

func TestNoDecisionToClaim(t *testing.T) {
	down := errors.New("database down")
	for stored, want := range map[error]error{ai.ErrNoDecision: tasks.ErrNone, down: down} {
		if _, err := DecisionQueue(&fakeRepository{claimErr: stored}, time.Minute).Claim(context.Background(), decisionWorker); !errors.Is(err, want) {
			t.Errorf("%v: %v, want %v", stored, err, want)
		}
	}
}

func TestDecisionReports(t *testing.T) {
	down := errors.New("database down")
	for name, tc := range map[string]struct {
		status, category string
		meanwhile        bool
		stored, want     error
		result           tasks.Record
		usage            int
		failures         []string
	}{
		"accepted plan":        {status: "accepted", result: tasks.Record{Status: tasks.StatusSucceeded}, usage: 1},
		"failed after a plan":  {status: "accepted", category: "runner", result: tasks.Record{Status: tasks.StatusSucceeded}, failures: []string{"runner"}},
		"no plan":              {status: "running", result: tasks.Record{Status: tasks.StatusFailed, ErrorCategory: "plan_not_submitted"}, failures: []string{"plan_not_submitted"}},
		"closed by the engine": {status: "fallback", result: tasks.Record{Status: tasks.StatusFailed, ErrorCategory: "plan_not_submitted"}, failures: []string{"plan_not_submitted"}},
		"failed run":           {status: "running", category: "provider", result: tasks.Record{Status: tasks.StatusFailed, ErrorCategory: "provider"}, failures: []string{"provider"}},
		"plan during failure":  {status: "running", category: "runner", meanwhile: true, result: tasks.Record{Status: tasks.StatusSucceeded}, failures: []string{"runner"}},
		"unknown failed run":   {category: "runner", stored: ai.ErrDecisionNotFound, want: tasks.ErrNotFound, failures: []string{"runner"}},
		"unknown decision":     {stored: ai.ErrDecisionNotFound, want: tasks.ErrNotFound},
		"read fails":           {stored: down, want: down},
	} {
		repository := &fakeRepository{record: ai.DecisionRecord{ID: "decision", Status: tc.status}, err: tc.stored, acceptedMeanwhile: tc.meanwhile}
		result, err := DecisionQueue(repository, time.Minute).Finish(context.Background(), "decision", tasks.Report{Category: tc.category})
		if !errors.Is(err, tc.want) || !reflect.DeepEqual(result, tc.result) || repository.usage != tc.usage || !reflect.DeepEqual(repository.failures, tc.failures) {
			t.Errorf("%s: %+v %v, %d usages, failures %v", name, result, err, repository.usage, repository.failures)
		}
	}
}
