// Offers battle decisions and background drafts to the dispatch API, which hands them to
// agent workers.

package mcpserver

import (
	"context"
	"errors"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/generation"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/dispatch"
)

// DecisionJobs offers the battle decisions that wait for a model.
func DecisionJobs(repository ai.DecisionRepository) dispatch.DecisionJobs {
	return dispatch.DecisionJobs{Name: jobs.DecisionType, Queue: decisionQueue{repository}}
}

// BackgroundJobs offers the faction backgrounds that wait for a draft.
func BackgroundJobs(repository generation.WorkerRepository) dispatch.GenerationJobs {
	return dispatch.GenerationJobs{Name: jobs.BackgroundType, TokenPrefix: generationLeasePrefix, Queue: backgroundQueue{repository}}
}

type decisionQueue struct{ repository ai.DecisionRepository }

func (q decisionQueue) Claim(ctx context.Context, worker dispatch.Worker) (dispatch.Job, error) {
	record, err := q.repository.ClaimModelDecision(ctx, worker.ID, worker.ProfileIDs, worker.APIModelSelection, worker.Lease)
	if errors.Is(err, ai.ErrNoDecision) {
		return dispatch.Job{}, dispatch.ErrNoJob
	}
	if err != nil {
		return dispatch.Job{}, err
	}
	job := dispatch.Job{
		RequestID: record.ID,
		Claim: map[string]any{
			"profileId":       record.ProfileID,
			"modelIdentifier": record.ModelIdentifier,
			"reasoningEffort": record.ReasoningEffort,
			"doctrine":        record.Observation.Doctrine,
			"factionName":     record.Observation.FactionName,
			"background":      record.Observation.Background,
			"traceparent":     record.Traceparent,
			"tracestate":      record.Tracestate,
			"createdAt":       record.CreatedAt,
			"claimedAt":       record.ClaimedAt,
			"battleId":        record.BattleID,
			"factionId":       record.FactionID,
			"attempt":         record.Attempt,
			"targetTick":      record.TargetTick,
		},
		LogAttributes: []any{"battle_id", record.BattleID, "attempt", record.Attempt, "faction_id", record.FactionID, "target_tick", record.TargetTick,
			"profile_id", record.ProfileID, "provider", record.Provider, "runtime", record.Runtime},
	}
	if record.LeaseExpiresAt != nil {
		job.ExpiresAt = *record.LeaseExpiresAt
	}
	return job, nil
}

func (q decisionQueue) Fail(ctx context.Context, requestID, category string, usage agents.Usage, metadata map[string]any) error {
	return q.repository.FinishDecisionFailure(ctx, requestID, category, usage, metadata)
}

func (q decisionQueue) Accepted(ctx context.Context, requestID string) (bool, error) {
	record, err := q.repository.GetDecision(ctx, requestID)
	return record.Status == "accepted", err
}

func (q decisionQueue) RecordUsage(ctx context.Context, requestID string, usage agents.Usage, metadata map[string]any) error {
	return q.repository.RecordDecisionUsage(ctx, requestID, usage, metadata)
}

type backgroundQueue struct{ repository generation.WorkerRepository }

func (q backgroundQueue) Claim(ctx context.Context, worker dispatch.Worker) (dispatch.Job, error) {
	job, err := q.repository.Claim(ctx, worker.ID, worker.ProfileIDs)
	if errors.Is(err, generation.ErrNotFound) {
		return dispatch.Job{}, dispatch.ErrNoJob
	}
	if err != nil {
		return dispatch.Job{}, err
	}
	return dispatch.Job{
		RequestID: job.ID,
		ExpiresAt: job.ExpiresAt,
		Claim: map[string]any{
			"jobType":                 jobs.BackgroundType,
			"profileId":               job.ProfileID,
			"executionTimeoutSeconds": job.ExecutionSeconds,
		},
	}, nil
}

func (q backgroundQueue) Finish(ctx context.Context, requestID, category string, usage agents.Usage, metadata map[string]any) (bool, error) {
	return q.repository.Finish(ctx, requestID, category, usage, metadata)
}
