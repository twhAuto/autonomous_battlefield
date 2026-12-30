// Offers battle decisions to the dispatch API as agent tasks.

package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/dispatch"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

// reportWindow is added to a decision's time, so that a run that uses all of it can still
// report before its lease ends.
const reportWindow = 5 * time.Second

// DecisionQueue offers the battle decisions that wait for a model. Each may run for timeout.
func DecisionQueue(repository ai.DecisionRepository, timeout time.Duration) dispatch.Queue {
	return decisionQueue{repository, timeout}
}

type decisionQueue struct {
	repository ai.DecisionRepository
	timeout    time.Duration
}

func (q decisionQueue) Claim(ctx context.Context, worker tasks.Worker) (tasks.Record, error) {
	decision, err := q.repository.ClaimModelDecision(ctx, worker.ID, worker.ProfileIDs, true, q.timeout+reportWindow)
	if errors.Is(err, ai.ErrNoDecision) {
		return tasks.Record{}, tasks.ErrNone
	}
	if err != nil {
		return tasks.Record{}, err
	}
	input, err := json.Marshal(jobs.DecisionInput{
		BattleID: decision.BattleID, Attempt: decision.Attempt, FactionID: decision.FactionID, TargetTick: decision.TargetTick,
		FactionName: decision.Observation.FactionName, Background: decision.Observation.Background, Doctrine: decision.Observation.Doctrine,
	})
	if err != nil {
		return tasks.Record{}, err
	}
	return tasks.Record{
		ID: decision.ID, Type: jobs.DecisionType, ProfileID: decision.ProfileID, Runtime: decision.Runtime,
		ModelIdentifier: decision.ModelIdentifier, ReasoningEffort: decision.ReasoningEffort, Input: input, ExpiresAt: q.runEnd(decision),
		Traceparent: decision.Traceparent, Tracestate: decision.Tracestate, CreatedAt: decision.CreatedAt, ClaimedAt: decision.ClaimedAt,
	}, nil
}

// runEnd is when the run must stop: with the lease, which counts from the decision's
// creation, and never later than the full time after the claim.
func (q decisionQueue) runEnd(decision ai.DecisionRecord) time.Time {
	if decision.LeaseExpiresAt == nil {
		return time.Time{}
	}
	if decision.ClaimedAt != nil && decision.ClaimedAt.Add(q.timeout).Before(*decision.LeaseExpiresAt) {
		return decision.ClaimedAt.Add(q.timeout)
	}
	return *decision.LeaseExpiresAt
}

// Finish records the end of a run. An accepted plan counts even when the run failed after it.
func (q decisionQueue) Finish(ctx context.Context, requestID string, report tasks.Report) (tasks.Record, error) {
	if report.Category == "" {
		accepted, err := q.accepted(ctx, requestID)
		if err != nil {
			return tasks.Record{}, err
		}
		if accepted {
			return tasks.Record{Status: tasks.StatusSucceeded}, q.repository.RecordDecisionUsage(ctx, requestID, report.Usage, report.Metadata)
		}
		report.Category = "plan_not_submitted"
	}
	if err := q.repository.FinishDecisionFailure(ctx, requestID, report.Category, report.Usage, report.Metadata); err != nil {
		return tasks.Record{}, err
	}
	// The update waited for a plan that was being stored as the run ended, so read after it.
	accepted, err := q.accepted(ctx, requestID)
	if err != nil {
		return tasks.Record{}, err
	}
	if accepted {
		return tasks.Record{Status: tasks.StatusSucceeded}, nil
	}
	return tasks.Record{Status: tasks.StatusFailed, ErrorCategory: report.Category}, nil
}

func (q decisionQueue) accepted(ctx context.Context, requestID string) (bool, error) {
	decision, err := q.repository.GetDecision(ctx, requestID)
	if errors.Is(err, ai.ErrDecisionNotFound) {
		return false, tasks.ErrNotFound
	}
	return decision.Status == "accepted", err
}
