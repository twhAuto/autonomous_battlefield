// Persists decision windows, model claims, versioned submissions, fallbacks, usage, and
// faction-scoped history in PostgreSQL.

package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/briefing"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
)

type decisionRow interface{ Scan(...any) error }

const decisionColumns = `id, battle_id, attempt, faction_id, target_tick, version, status,
controller_type, profile_id, provider, runtime, model_identifier, prompt_version, tool_schema_version,
observation, observation_hash, resolved_plan, fallback_source, error_category, usage, provider_metadata,
idempotency_key, traceparent, tracestate, created_at, resolved_at, lease_expires_at, reasoning_effort, claimed_at, context_served_at, runner_completed_at`

func (r *Postgres) CreateOrReuseDecision(ctx context.Context, params ai.CreateDecisionParams) (ai.DecisionRecord, error) {
	ctx, span := tracing.StartDatabaseSpan(ctx, "create_decision")
	defer span.End()
	observation, err := json.Marshal(params.Observation)
	if err != nil {
		return ai.DecisionRecord{}, fmt.Errorf("marshal decision observation: %w", err)
	}
	var previousPlan []byte
	var previousSource string
	previousErr := r.db.QueryRow(ctx, `
		SELECT resolved_plan, CASE WHEN fallback_source = '' THEN 'retry_reuse' ELSE fallback_source END
		FROM battle_decisions
		WHERE battle_id = $1 AND faction_id = $2 AND target_tick = $3 AND observation_hash = $4
		  AND status IN ('accepted', 'fallback') AND resolved_plan IS NOT NULL
          AND prompt_version=$5 AND tool_schema_version=$6 AND profile_id=$7
          AND provider=$8 AND runtime=$9 AND model_identifier=$10 AND reasoning_effort=$11
		ORDER BY attempt DESC LIMIT 1
	`, params.BattleID, params.FactionID, params.TargetTick, params.ObservationHash,
		params.PromptVersion, params.ToolSchemaVersion, params.ProfileID, params.Provider, params.Runtime,
		params.ModelIdentifier, params.ReasoningEffort).Scan(&previousPlan, &previousSource)
	if previousErr != nil && !errors.Is(previousErr, pgx.ErrNoRows) {
		return ai.DecisionRecord{}, fmt.Errorf("find reusable decision: %w", previousErr)
	}
	status := "pending"
	var resolved any
	if previousErr == nil {
		status, resolved = "accepted", previousPlan
	}
	row := r.db.QueryRow(ctx, `
		WITH stored AS (
			INSERT INTO battle_decisions (id, battle_id, attempt, faction_id, target_tick, status, controller_type,
				profile_id, provider, runtime, model_identifier, prompt_version, tool_schema_version,
				observation, observation_hash, resolved_plan, fallback_source, traceparent, tracestate, reasoning_effort, resolved_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,
				CASE WHEN $16::jsonb IS NULL THEN NULL ELSE now() END)
			ON CONFLICT (battle_id, attempt, faction_id, target_tick) DO UPDATE SET battle_id = EXCLUDED.battle_id
			RETURNING *
		), notified AS (
			SELECT pg_notify('`+tasks.ReadyChannel+`', profile_id) AS sent
			FROM stored WHERE controller_type='model' AND status='pending'
		)
		SELECT `+decisionColumns+` FROM stored LEFT JOIN notified ON true`,
		params.ID, params.BattleID, params.Attempt, params.FactionID, params.TargetTick, status, params.ControllerType,
		params.ProfileID, params.Provider, params.Runtime, params.ModelIdentifier, params.PromptVersion,
		params.ToolSchemaVersion, observation, params.ObservationHash, resolved, previousSource,
		params.Traceparent, params.Tracestate, params.ReasoningEffort)
	return scanDecision(row)
}

func (r *Postgres) GetDecision(ctx context.Context, id string) (ai.DecisionRecord, error) {
	record, err := scanDecision(r.db.QueryRow(ctx, `SELECT `+decisionColumns+` FROM battle_decisions WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ai.DecisionRecord{}, ai.ErrDecisionNotFound
	}
	return record, err
}

// CountPendingWindowDecisions counts a decision window's unresolved rows without reading
// their frozen observations. The engine polls it while models work, then reads the full
// window once. battle_decisions_window_idx serves the filter.
func (r *Postgres) CountPendingWindowDecisions(ctx context.Context, battleID string, attempt int, targetTick uint64) (int, error) {
	var count int
	err := r.db.QueryRow(ctx, `SELECT count(*) FROM battle_decisions WHERE battle_id=$1 AND attempt=$2 AND target_tick=$3 AND status IN ('pending','running')`, battleID, attempt, targetTick).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count pending decisions: %w", err)
	}
	return count, nil
}

func (r *Postgres) ListWindowDecisions(ctx context.Context, battleID string, attempt int, targetTick uint64) ([]ai.DecisionRecord, error) {
	rows, err := r.db.Query(ctx, `SELECT `+decisionColumns+` FROM battle_decisions WHERE battle_id=$1 AND attempt=$2 AND target_tick=$3 ORDER BY faction_id`, battleID, attempt, targetTick)
	if err != nil {
		return nil, fmt.Errorf("list decision window: %w", err)
	}
	defer rows.Close()
	result := make([]ai.DecisionRecord, 0, 2)
	for rows.Next() {
		record, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (r *Postgres) ListBattleDecisions(ctx context.Context, battleID string, attempt int) ([]ai.DecisionRecord, error) {
	rows, err := r.db.Query(ctx, `SELECT `+decisionColumns+` FROM battle_decisions WHERE battle_id=$1 AND attempt=$2 ORDER BY target_tick,faction_id`, battleID, attempt)
	if err != nil {
		return nil, fmt.Errorf("list battle decisions: %w", err)
	}
	defer rows.Close()
	result := make([]ai.DecisionRecord, 0)
	for rows.Next() {
		record, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, record)
	}
	return result, rows.Err()
}

func (r *Postgres) SubmitDecisionPlan(ctx context.Context, submission ai.PlanSubmission) (ai.SubmissionResult, error) {
	plan, err := json.Marshal(submission.Plan)
	if err != nil {
		return ai.SubmissionResult{}, err
	}
	var status string
	err = r.db.QueryRow(ctx, `
		UPDATE battle_decisions SET status='accepted', resolved_plan=$5, idempotency_key=$4,
			version=version+1, resolved_at=now(), lease_owner=NULL, lease_expires_at=NULL
		WHERE id=$1 AND version=$2 AND target_tick=$3 AND status IN ('pending','running')
		RETURNING status
	`, submission.RequestID, submission.ExpectedVersion, submission.TargetTick, submission.IdempotencyKey, plan).Scan(&status)
	if err == nil {
		return ai.SubmissionResult{Accepted: true, Status: status}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return ai.SubmissionResult{}, fmt.Errorf("submit decision plan: %w", err)
	}
	var storedKey string
	err = r.db.QueryRow(ctx, `SELECT status, idempotency_key FROM battle_decisions WHERE id=$1`, submission.RequestID).Scan(&status, &storedKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return ai.SubmissionResult{}, ai.ErrDecisionNotFound
	}
	if err != nil {
		return ai.SubmissionResult{}, err
	}
	if storedKey == submission.IdempotencyKey && status == "accepted" {
		return ai.SubmissionResult{Accepted: true, Status: status}, nil
	}
	return ai.SubmissionResult{Status: status, Errors: []ai.ValidationIssue{{Field: "expectedVersion", Code: "conflict", Message: "decision was already resolved or changed"}}}, nil
}

func (r *Postgres) ResolveDecisionFallback(ctx context.Context, id string, expectedVersion int64, plan controller.PlanProposal, source, category string) (bool, error) {
	payload, err := json.Marshal(plan)
	if err != nil {
		return false, err
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE battle_decisions SET status='fallback', resolved_plan=$3, fallback_source=$4,
			error_category=$5, version=version+1, resolved_at=now(), lease_owner=NULL, lease_expires_at=NULL
		WHERE id=$1 AND version=$2 AND status IN ('pending','running','failed')
	`, id, expectedVersion, payload, source, category)
	if err != nil {
		return false, fmt.Errorf("resolve decision fallback: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// minClaimWindow is the least window time worth starting a model run for. A
// decision closer to its deadline stays pending and falls back when the window closes.
// Leases shorter than twice this need at least half the lease left instead, so a short
// configured timeout still lets fresh decisions run.
const minClaimWindow = 10 * time.Second

// ClaimModelDecision measures the lease from the decision's creation, not from the
// claim, so a run that waited for a slot gets only the window it has left. The lease
// still includes the worker's grace; docs/architecture/ai-decisions.md gives how it
// lines up with the engine's fallback.
func (r *Postgres) ClaimModelDecision(ctx context.Context, owner string, profileIDs []string, includeAPI bool, lease time.Duration) (ai.DecisionRecord, error) {
	ctx, span := tracing.StartDatabaseSpan(ctx, "claim_decision")
	defer span.End()
	if len(profileIDs) == 0 {
		return ai.DecisionRecord{}, ai.ErrNoDecision
	}
	row := r.db.QueryRow(ctx, `
		WITH candidate AS (
			SELECT id FROM battle_decisions
			WHERE controller_type='model' AND profile_id = ANY($3::text[]) AND ($5::boolean OR runtime <> 'api')
			  AND (status='pending' OR (status='running' AND lease_expires_at <= now()))
			  AND created_at + $2::interval >= now() + $4::interval
			ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 1
		), claimed AS (
			UPDATE battle_decisions d SET status='running', lease_owner=$1, lease_expires_at=d.created_at+$2::interval
			FROM candidate WHERE d.id=candidate.id RETURNING d.*
		)
		SELECT `+decisionColumns+` FROM claimed`,
		owner, lease.String(), profileIDs, min(minClaimWindow, lease/2).String(), includeAPI)
	record, err := scanDecision(row)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && record.Status != "running") {
		return ai.DecisionRecord{}, ai.ErrNoDecision
	}
	return record, err
}

func (r *Postgres) FinishDecisionFailure(ctx context.Context, id, category string, usage agents.Usage, metadata map[string]any) error {
	usageJSON, _ := json.Marshal(usage)
	metadataJSON, _ := json.Marshal(metadata)
	_, err := r.db.Exec(ctx, `UPDATE battle_decisions SET status=CASE WHEN status='running' THEN 'failed' ELSE status END, error_category=$2, usage=$3,
		provider_metadata=provider_metadata || $4::jsonb, resolved_at=COALESCE(resolved_at, now()),
		runner_completed_at=CASE WHEN $4::jsonb ? 'runnerDurationMs' THEN COALESCE(runner_completed_at, now()) ELSE runner_completed_at END,
		lease_owner=NULL, lease_expires_at=NULL
		WHERE id=$1 AND status IN ('running','accepted','fallback')`, id, category, usageJSON, metadataJSON)
	return err
}

func (r *Postgres) RecordDecisionUsage(ctx context.Context, id string, usage agents.Usage, metadata map[string]any) error {
	usageJSON, _ := json.Marshal(usage)
	metadataJSON, _ := json.Marshal(metadata)
	_, err := r.db.Exec(
		ctx,
		`UPDATE battle_decisions SET runner_completed_at=COALESCE(runner_completed_at, now()), usage=$2, provider_metadata=provider_metadata || $3::jsonb WHERE id=$1 AND status IN ('accepted','fallback')`,
		id,
		usageJSON,
		metadataJSON,
	)
	return err
}

func (r *Postgres) RecordDecisionValidation(ctx context.Context, id string) (int, error) {
	var failures int
	err := r.db.QueryRow(ctx, `UPDATE battle_decisions
		SET provider_metadata=jsonb_set(provider_metadata, '{validationFailures}',
			to_jsonb(COALESCE((provider_metadata->>'validationFailures')::integer, 0) + 1), true)
		WHERE id=$1 AND status IN ('pending','running')
		RETURNING (provider_metadata->>'validationFailures')::integer`, id).Scan(&failures)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return failures, err
}

func scanDecision(row decisionRow) (ai.DecisionRecord, error) {
	var record ai.DecisionRecord
	var observation, plan, usage, metadata []byte
	err := row.Scan(&record.ID, &record.BattleID, &record.Attempt, &record.FactionID, &record.TargetTick, &record.Version, &record.Status,
		&record.ControllerType, &record.ProfileID, &record.Provider, &record.Runtime, &record.ModelIdentifier,
		&record.PromptVersion, &record.ToolSchemaVersion, &observation, &record.ObservationHash, &plan,
		&record.FallbackSource, &record.ErrorCategory, &usage, &metadata, &record.IdempotencyKey,
		&record.Traceparent, &record.Tracestate,
		&record.CreatedAt, &record.ResolvedAt, &record.LeaseExpiresAt, &record.ReasoningEffort, &record.ClaimedAt, &record.ContextServedAt, &record.RunnerCompletedAt)
	if err != nil {
		return ai.DecisionRecord{}, err
	}
	if err := json.Unmarshal(observation, &record.Observation); err != nil {
		return ai.DecisionRecord{}, err
	}
	if len(plan) > 0 && string(plan) != "null" {
		var value controller.PlanProposal
		if err := json.Unmarshal(plan, &value); err != nil {
			return ai.DecisionRecord{}, err
		}
		record.ResolvedPlan = &value
	}
	if len(usage) > 0 {
		_ = json.Unmarshal(usage, &record.Usage)
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &record.ProviderMetadata)
	}
	return record, nil
}

// ListFactionMemory filters before retrieval; another faction or attempt must
// never enter a model context, even if a downstream filter would discard it.
func (r *Postgres) ListFactionMemory(ctx context.Context, battleID string, attempt int, factionID string, beforeTick uint64) ([]ai.FactionMemoryEntry, error) {
	rows, err := r.db.Query(ctx, `SELECT `+decisionColumns+` FROM battle_decisions
        WHERE battle_id=$1 AND attempt=$2 AND faction_id=$3 AND target_tick<$4
          AND status IN ('accepted','fallback') AND resolved_plan IS NOT NULL
        ORDER BY target_tick DESC LIMIT $5`, battleID, attempt, factionID, beforeTick, briefing.FactionMemoryLimit)
	if err != nil {
		return nil, fmt.Errorf("list faction memory: %w", err)
	}
	defer rows.Close()
	var records []ai.DecisionRecord
	for rows.Next() {
		record, err := scanDecision(rows)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	events, err := r.listOutcomeEvents(ctx, battleID, attempt, records, beforeTick)
	if err != nil {
		return nil, err
	}
	return briefing.BuildFactionMemory(records, events, battleID, attempt, factionID, beforeTick), nil
}

// listOutcomeEvents reads only the outcome event types inside the remembered windows.
// The battlefield is fully visible, so enemy losses are faction-visible facts.
func (r *Postgres) listOutcomeEvents(ctx context.Context, battleID string, attempt int, records []ai.DecisionRecord, beforeTick uint64) ([]briefing.OutcomeEvent, error) {
	if len(records) == 0 {
		return nil, nil
	}
	from := records[0].TargetTick
	for _, record := range records {
		from = min(from, record.TargetTick)
	}
	rows, err := r.db.Query(ctx, `SELECT tick, type, COALESCE(payload->>'factionId',''), COALESCE(payload->>'kind',''), COALESCE(payload->>'reason','')
        FROM battle_events WHERE battle_id=$1 AND attempt=$2 AND tick>=$3 AND tick<$4
          AND type IN ('unit_recruited','unit_destroyed','building_constructed','building_destroyed','production_skipped')`,
		battleID, attempt, from, beforeTick)
	if err != nil {
		return nil, fmt.Errorf("list plan outcome events: %w", err)
	}
	defer rows.Close()
	var events []briefing.OutcomeEvent
	for rows.Next() {
		var event briefing.OutcomeEvent
		if err := rows.Scan(&event.Tick, &event.Type, &event.FactionID, &event.Kind, &event.Reason); err != nil {
			return nil, fmt.Errorf("scan plan outcome event: %w", err)
		}
		events = append(events, event)
	}
	return events, rows.Err()
}

func (r *Postgres) AgentEnabled(ctx context.Context) (bool, error) {
	var enabled bool
	err := r.db.QueryRow(ctx, `SELECT ai_enabled FROM runtime_policy WHERE id`).Scan(&enabled)
	return enabled, err
}

// RecordDecisionContextServed records only the first successful context read for
// the current claim. Repeated reads cannot make the apparent setup time longer.
func (r *Postgres) RecordDecisionContextServed(ctx context.Context, id string) error {
	_, err := r.db.Exec(ctx, `UPDATE battle_decisions SET context_served_at=COALESCE(context_served_at, clock_timestamp()) WHERE id=$1 AND status='running'`, id)
	return err
}
