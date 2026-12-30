// Persists decision windows and their plans, and asks models for a plan through an agent task
// with the same ID. A decision is open until the engine settles it; until then its task says
// how far the model is.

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
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

// decisionTables joins each decision with the task that asks a model for it. A scripted
// decision and a plan reused after a retry have none.
const decisionTables = `battle_decisions d LEFT JOIN agent_tasks t ON t.id = d.id`

const decisionColumns = `d.id, d.battle_id, d.attempt, d.faction_id, d.target_tick, d.version, d.status, COALESCE(t.status, ''),
d.controller_type, d.profile_id, d.provider, d.runtime, d.model_identifier, d.reasoning_effort, d.prompt_version, d.tool_schema_version,
d.observation, d.observation_hash, COALESCE(d.resolved_plan, t.answer->'plan'), d.fallback_source, COALESCE(t.error_category, ''),
COALESCE(t.usage, '{}'), COALESCE(t.metadata, '{}'), d.created_at, COALESCE(d.resolved_at, t.finished_at), t.claimed_at, t.context_served_at, t.reported_at`

// decisionAnswer is what a decision's task stores once the model has submitted a valid plan.
type decisionAnswer struct {
	IdempotencyKey string                  `json:"idempotencyKey"`
	Plan           controller.PlanProposal `json:"plan"`
}

// CreateOrReuseDecision opens a decision of a battle's current attempt and, unless its plan is already known, creates the
// task that asks a model for one. A plan is known when a scripted controller made it, or when
// an earlier attempt of the battle decided the same thing.
func (r *Postgres) CreateOrReuseDecision(ctx context.Context, params ai.CreateDecisionParams) (ai.DecisionRecord, error) {
	ctx, span := tracing.StartDatabaseSpan(ctx, "create_decision")
	defer span.End()
	observation, err := json.Marshal(params.Observation)
	if err != nil {
		return ai.DecisionRecord{}, fmt.Errorf("marshal decision observation: %w", err)
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return ai.DecisionRecord{}, fmt.Errorf("begin decision: %w", err)
	}
	defer tx.Rollback(ctx)
	plan, source, err := knownPlan(ctx, tx, params)
	if err != nil {
		return ai.DecisionRecord{}, err
	}
	status := "accepted"
	if plan == nil {
		status = "pending"
	}
	created, err := tx.Exec(ctx, `
		INSERT INTO battle_decisions (id, battle_id, attempt, faction_id, target_tick, status, controller_type,
			profile_id, provider, runtime, model_identifier, prompt_version, tool_schema_version,
			observation, observation_hash, resolved_plan, fallback_source, traceparent, tracestate, reasoning_effort, resolved_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20, CASE WHEN $6 = 'accepted' THEN now() END)
		ON CONFLICT (battle_id, attempt, faction_id, target_tick) DO NOTHING`,
		params.ID, params.BattleID, params.Attempt, params.FactionID, params.TargetTick, status, params.ControllerType,
		params.ProfileID, params.Provider, params.Runtime, params.ModelIdentifier, params.PromptVersion,
		params.ToolSchemaVersion, observation, params.ObservationHash, plan, source,
		params.Traceparent, params.Tracestate, params.ReasoningEffort)
	if err != nil {
		return ai.DecisionRecord{}, fmt.Errorf("create decision: %w", err)
	}
	if created.RowsAffected() == 1 && plan == nil {
		if err := askModel(ctx, tx, params); err != nil {
			return ai.DecisionRecord{}, fmt.Errorf("create decision task: %w", err)
		}
	}
	record, err := scanDecision(tx.QueryRow(ctx, `SELECT `+decisionColumns+` FROM `+decisionTables+`
		WHERE d.battle_id=$1 AND d.attempt=$2 AND d.faction_id=$3 AND d.target_tick=$4`, params.BattleID, params.Attempt, params.FactionID, params.TargetTick))
	if err != nil {
		return ai.DecisionRecord{}, err
	}
	return record, tx.Commit(ctx)
}

// knownPlan returns the plan of an earlier attempt that saw and asked for the same, with where
// that plan came from, or else the plan of a scripted controller.
func knownPlan(ctx context.Context, tx pgx.Tx, params ai.CreateDecisionParams) (plan []byte, source string, err error) {
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(d.resolved_plan, t.answer->'plan'), CASE WHEN d.fallback_source = '' THEN 'retry_reuse' ELSE d.fallback_source END
		FROM `+decisionTables+`
		WHERE d.battle_id = $1 AND d.faction_id = $2 AND d.target_tick = $3 AND d.observation_hash = $4
		  AND (d.resolved_plan IS NOT NULL OR t.status = 'succeeded')
		  AND d.prompt_version = $5 AND d.tool_schema_version = $6 AND d.profile_id = $7
		  AND d.provider = $8 AND d.runtime = $9 AND d.model_identifier = $10 AND d.reasoning_effort = $11
		ORDER BY d.attempt DESC LIMIT 1
	`, params.BattleID, params.FactionID, params.TargetTick, params.ObservationHash,
		params.PromptVersion, params.ToolSchemaVersion, params.ProfileID, params.Provider, params.Runtime,
		params.ModelIdentifier, params.ReasoningEffort).Scan(&plan, &source)
	if err == nil {
		return plan, source, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", fmt.Errorf("find reusable decision: %w", err)
	}
	if params.Plan == nil {
		return nil, "", nil
	}
	plan, err = json.Marshal(params.Plan)
	return plan, "", err
}

const (
	// reportWindow is added to a decision's time, so that a run that uses all of it can still report.
	reportWindow = 5 * time.Second
	// minRunWindow is the least time worth starting a model run for. When less than twice this
	// is available in all, half of it must be left instead, so that a short timeout still lets
	// a fresh decision run.
	minRunWindow = 10 * time.Second
)

// askModel creates the task of a decision. Its time counts from here rather than from the
// claim, because the engine waits from here; docs/architecture/ai-decisions.md says how the
// two line up. The runs of a battle share one limit, unless the battle is exempt. An attempt
// that has ended gets no task, and the row lock makes a stop, an expiry or a requeue wait until
// it can see the task and close it.
func askModel(ctx context.Context, tx pgx.Tx, params ai.CreateDecisionParams) error {
	task := tasks.New{
		ID: params.ID, Type: jobs.DecisionType, Priority: jobs.DecisionPriority, ProfileID: params.ProfileID, Runtime: params.Runtime,
		ModelIdentifier: params.ModelIdentifier, ReasoningEffort: params.ReasoningEffort, ModelLabel: params.ModelIdentifier, PromptVersion: params.PromptVersion,
		Input: jobs.DecisionInput{
			BattleID: params.BattleID, Attempt: params.Attempt, FactionID: params.FactionID, TargetTick: params.TargetTick,
			FactionName: params.Observation.FactionName, Background: params.Observation.Background, Doctrine: params.Observation.Doctrine,
		},
		Traceparent: params.Traceparent, Tracestate: params.Tracestate,
	}
	task.RunWithin, task.FinishWithin = params.Timeout, params.Timeout+reportWindow
	task.StartWithin = task.FinishWithin - min(minRunWindow, task.FinishWithin/2)
	err := tx.QueryRow(ctx, `SELECT r.owner_id, CASE WHEN r.decision_budget_exempt THEN 0 ELSE p.decision_executions END
		FROM battle_runs r CROSS JOIN runtime_policy p WHERE r.id = $1 AND r.status = 'running' AND r.attempt = $2 FOR SHARE OF r`,
		params.BattleID, params.Attempt).Scan(&task.OwnerID, &task.RunLimit)
	if errors.Is(err, pgx.ErrNoRows) {
		return queue.ErrLeaseLost
	}
	if err != nil {
		return err
	}
	if task.RunLimit > 0 {
		task.RunGroup = params.BattleID
	}
	_, err = tasks.NewStore(tx).Create(ctx, task)
	return err
}

func (r *Postgres) GetDecision(ctx context.Context, id string) (ai.DecisionRecord, error) {
	return getDecision(ctx, r.db, id)
}

func getDecision(ctx context.Context, db postgres.DBTX, id string) (ai.DecisionRecord, error) {
	record, err := scanDecision(db.QueryRow(ctx, `SELECT `+decisionColumns+` FROM `+decisionTables+` WHERE d.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return ai.DecisionRecord{}, ai.ErrDecisionNotFound
	}
	return record, err
}

// CountPendingWindowDecisions counts the decisions of a window that a model can still answer,
// without reading their frozen observations. The engine polls it while models work, then reads
// the full window once. battle_decisions_window_idx serves the filter.
func (r *Postgres) CountPendingWindowDecisions(ctx context.Context, battleID string, attempt int, targetTick uint64) (int, error) {
	for {
		var count int
		var overdue []string
		err := r.db.QueryRow(ctx, `SELECT count(*), COALESCE(array_agg(t.id::text) FILTER (WHERE t.expires_at <= now()), '{}')
			FROM battle_decisions d JOIN agent_tasks t ON t.id = d.id
			WHERE d.battle_id=$1 AND d.attempt=$2 AND d.target_tick=$3 AND t.status IN ('queued','running')`, battleID, attempt, targetTick).Scan(&count, &overdue)
		if err != nil {
			return 0, fmt.Errorf("count pending decisions: %w", err)
		}
		if len(overdue) == 0 {
			return count, nil
		}
		// A worker may be starting an overdue one at this moment. Count again once that is settled.
		if err := tasks.NewStore(r.db).Expire(ctx, overdue...); err != nil {
			return 0, fmt.Errorf("close overdue decisions: %w", err)
		}
	}
}

func (r *Postgres) ListWindowDecisions(ctx context.Context, battleID string, attempt int, targetTick uint64) ([]ai.DecisionRecord, error) {
	return r.listDecisions(ctx, "list decision window", `WHERE d.battle_id=$1 AND d.attempt=$2 AND d.target_tick=$3 ORDER BY d.faction_id`, battleID, attempt, targetTick)
}

func (r *Postgres) ListBattleDecisions(ctx context.Context, battleID string, attempt int) ([]ai.DecisionRecord, error) {
	return r.listDecisions(ctx, "list battle decisions", `WHERE d.battle_id=$1 AND d.attempt=$2 ORDER BY d.target_tick,d.faction_id`, battleID, attempt)
}

func (r *Postgres) listDecisions(ctx context.Context, action, condition string, args ...any) ([]ai.DecisionRecord, error) {
	rows, err := r.db.Query(ctx, `SELECT `+decisionColumns+` FROM `+decisionTables+` `+condition, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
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
	return result, rows.Err()
}

// SettleDecision ends the wait for a model and stores the plan that the battle plays: the
// model's, or the fallback when there is none. An answer that arrives at this moment either
// makes it into the decision or is refused. The returned decision has no plan when its battle
// was stopped, which leaves it open for good.
func (r *Postgres) SettleDecision(ctx context.Context, id string, fallback controller.PlanProposal, source string) (ai.DecisionRecord, error) {
	plan, err := json.Marshal(fallback)
	if err != nil {
		return ai.DecisionRecord{}, err
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return ai.DecisionRecord{}, fmt.Errorf("begin settling decision: %w", err)
	}
	defer tx.Rollback(ctx)
	if err := tasks.NewStore(tx).Close(ctx, tasks.CategoryTimeout, id); err != nil {
		return ai.DecisionRecord{}, fmt.Errorf("close decision task: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE battle_decisions d SET version = d.version + 1,
			status = CASE t.status WHEN 'succeeded' THEN 'accepted' ELSE 'fallback' END,
			resolved_plan = COALESCE(t.answer->'plan', $2),
			fallback_source = CASE t.status WHEN 'succeeded' THEN '' ELSE $3 END,
			resolved_at = CASE t.status WHEN 'succeeded' THEN t.finished_at ELSE now() END
		FROM agent_tasks t WHERE d.id = $1 AND t.id = d.id AND d.status = 'pending' AND t.error_category <> $4`,
		id, plan, source, ai.CategoryBattleStopped); err != nil {
		return ai.DecisionRecord{}, fmt.Errorf("settle decision: %w", err)
	}
	record, err := getDecision(ctx, tx, id)
	if err != nil {
		return ai.DecisionRecord{}, err
	}
	return record, tx.Commit(ctx)
}

// closeDecisions ends the open tasks of battles that will not use their plans, so no worker
// spends a model call on them.
func closeDecisions(ctx context.Context, tx pgx.Tx, battleIDs ...string) error {
	rows, err := tx.Query(ctx, `SELECT id::text FROM battle_decisions WHERE battle_id = ANY($1::uuid[]) AND status = 'pending'`, battleIDs)
	if err != nil {
		return err
	}
	open, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(open) == 0 {
		return err
	}
	return tasks.NewStore(tx).Close(ctx, ai.CategoryBattleStopped, open...)
}

// SubmitDecisionPlan stores a model's valid plan as the answer of the decision's task.
func (r *Postgres) SubmitDecisionPlan(ctx context.Context, submission ai.PlanSubmission) (ai.SubmissionResult, error) {
	store := tasks.NewStore(r.db)
	stored, err := store.Answer(ctx, submission.RequestID, decisionAnswer{IdempotencyKey: submission.IdempotencyKey, Plan: submission.Plan})
	if err != nil {
		return ai.SubmissionResult{}, fmt.Errorf("submit decision plan: %w", err)
	}
	if stored {
		return ai.SubmissionResult{Accepted: true, Status: "accepted"}, nil
	}
	task, err := store.Get(ctx, submission.RequestID)
	if errors.Is(err, tasks.ErrNotFound) {
		return ai.SubmissionResult{}, ai.ErrDecisionNotFound
	}
	if err != nil {
		return ai.SubmissionResult{}, err
	}
	// The same key again is the same submission, whatever the model wrote this time.
	var answer decisionAnswer
	if len(task.Answer) > 0 && json.Unmarshal(task.Answer, &answer) == nil && answer.IdempotencyKey == submission.IdempotencyKey {
		return ai.SubmissionResult{Accepted: true, Status: "accepted"}, nil
	}
	return ai.SubmissionResult{
		Status: decisionStatus("pending", task.Status),
		Errors: []ai.ValidationIssue{{Field: "expectedVersion", Code: "conflict", Message: "decision was already resolved or changed"}},
	}, nil
}

// RejectDecisionPlan counts an invalid plan. The last one allowed closes the decision's task.
func (r *Postgres) RejectDecisionPlan(ctx context.Context, id string) (bool, error) {
	return tasks.NewStore(r.db).Reject(ctx, id, ai.InvalidSubmissionLimit, "validation_limit")
}

// RecordDecisionContextServed records only the first successful context read of the run, so
// repeated reads cannot make the apparent setup time longer.
func (r *Postgres) RecordDecisionContextServed(ctx context.Context, id string) error {
	return tasks.NewStore(r.db).ContextServed(ctx, id)
}

func scanDecision(row pgx.Row) (ai.DecisionRecord, error) {
	var record ai.DecisionRecord
	var status, taskStatus, category string
	var observation, plan, usage, metadata []byte
	err := row.Scan(&record.ID, &record.BattleID, &record.Attempt, &record.FactionID, &record.TargetTick, &record.Version, &status, &taskStatus,
		&record.ControllerType, &record.ProfileID, &record.Provider, &record.Runtime, &record.ModelIdentifier, &record.ReasoningEffort,
		&record.PromptVersion, &record.ToolSchemaVersion, &observation, &record.ObservationHash, &plan, &record.FallbackSource, &category,
		&usage, &metadata, &record.CreatedAt, &record.ResolvedAt, &record.ClaimedAt, &record.ContextServedAt, &record.RunnerCompletedAt)
	if err != nil {
		return ai.DecisionRecord{}, err
	}
	record.Status, record.ErrorCategory = decisionStatus(status, taskStatus), decisionCategory(category)
	if record.Status == "failed" && taskStatus == "" {
		record.ErrorCategory = ai.CategoryBattleStopped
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
	_ = json.Unmarshal(usage, &record.Usage)
	_ = json.Unmarshal(metadata, &record.ProviderMetadata)
	return record, nil
}

// decisionStatus is what readers see: the decision's own status once it is settled, and
// before that how far its task is. A scripted decision that a crash left open has no task.
func decisionStatus(stored, task string) string {
	if stored != "pending" {
		return stored
	}
	switch task {
	case tasks.StatusQueued:
		return "pending"
	case tasks.StatusRunning:
		return "running"
	case tasks.StatusSucceeded:
		return "accepted"
	default:
		return "failed"
	}
}

// decisionCategory gives the task system's own error categories their names in battle history.
func decisionCategory(category string) string {
	switch category {
	case tasks.CategoryRunLimit:
		return "decision_budget"
	case tasks.CategoryNoSubmission:
		return "plan_not_submitted"
	case tasks.CategoryQueueTimeout:
		return "timeout"
	default:
		return category
	}
}

// ListFactionMemory filters before retrieval; another faction or attempt must
// never enter a model context, even if a downstream filter would discard it.
func (r *Postgres) ListFactionMemory(ctx context.Context, battleID string, attempt int, factionID string, beforeTick uint64) ([]ai.FactionMemoryEntry, error) {
	records, err := r.listDecisions(ctx, "list faction memory", `WHERE d.battle_id=$1 AND d.attempt=$2 AND d.faction_id=$3 AND d.target_tick<$4
          AND d.resolved_plan IS NOT NULL ORDER BY d.target_tick DESC LIMIT $5`, battleID, attempt, factionID, beforeTick, briefing.FactionMemoryLimit)
	if err != nil {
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
