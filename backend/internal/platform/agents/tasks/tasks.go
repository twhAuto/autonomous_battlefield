// Package tasks stores the work that models do. A service creates a task in the same
// transaction as its own record and gives both the same ID. A worker claims the task
// through the AI gateway, and the answer, the outcome and the usage stay on it. What a task
// is about stays with the service: here its type is only a name.
package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

// The error categories that the task system itself gives. Workers report others.
const (
	// CategoryQueueTimeout means that no worker started the task in time.
	CategoryQueueTimeout = "queue_timeout"
	// CategoryTimeout means that the run did not end in time.
	CategoryTimeout = "timeout"
	// CategoryNoSubmission means that the run ended well but gave no accepted answer.
	CategoryNoSubmission = "no_submission"
	// CategoryRunLimit means that the task's group had used up its runs when a worker came.
	CategoryRunLimit = "run_limit"
)

// ReadyChannel announces each queued task, with its type as the payload.
const ReadyChannel = "battlefield_agent_task_ready"

var (
	// ErrNone means that no task is waiting that the worker can run.
	ErrNone     = errors.New("no task available")
	ErrNotFound = errors.New("task not found")
)

// New is a task to create.
type New struct {
	// ID is also the ID of the creator's own record.
	ID   string
	Type string
	// Priority orders waiting tasks: a higher one is claimed first, then the oldest.
	Priority int
	// OwnerID is who the work is for.
	OwnerID string
	// ProfileID and Runtime name the model profile. ModelIdentifier and ReasoningEffort
	// freeze a choice within it; both empty run what the profile is configured with.
	ProfileID, Runtime, ModelIdentifier, ReasoningEffort string
	// ModelLabel and PromptVersion say what is asked of which model, for the record.
	ModelLabel, PromptVersion string
	// Input goes to the worker with the claim. Nil sends nothing.
	Input any
	// RunGroup and RunLimit cap how many tasks of one group may run. An empty group has no cap.
	RunGroup string
	RunLimit int
	// A task fails unless a worker claims it within StartWithin and ends it within RunWithin
	// of the claim. FinishWithin, when set, also ends a run that started late.
	StartWithin, RunWithin, FinishWithin time.Duration
	Traceparent, Tracestate              string
}

// Record is a stored task.
type Record struct {
	ID, Type, OwnerID                                    string
	Status                                               string
	ProfileID, Runtime, ModelIdentifier, ReasoningEffort string
	ModelLabel, PromptVersion                            string
	Input                                                json.RawMessage
	RunWithin                                            time.Duration
	// ExpiresAt is when a queued task gives up waiting, or a running one must have ended.
	ExpiresAt time.Time
	// Answer is what the model submitted. Only a succeeded task has one.
	Answer                  json.RawMessage
	ErrorCategory           string
	Traceparent, Tracestate string
	CreatedAt               time.Time
	ClaimedAt, FinishedAt   *time.Time
}

// Worker is who claims a task and what it can run.
type Worker struct {
	// ID is the worker's own name for itself.
	ID string
	// Runtime is the only one whose tasks the worker may run.
	Runtime    string
	Types      []string
	ProfileIDs []string
}

// Report is what a worker says at the end of a run.
type Report struct {
	// Category names the failure. It is empty after a run that ended well.
	Category string
	// Model is the model that ran, when the worker knows it.
	Model    string
	Usage    agents.Usage
	Metadata map[string]any
}

type Store struct{ db postgres.DBTX }

// NewStore works on a connection pool or, to create a task together with other rows, on
// the caller's transaction.
func NewStore(db postgres.DBTX) *Store { return &Store{db: db} }

// idPattern lets a malformed ID read as "not found" instead of a database error.
var idPattern = regexp.MustCompile(`^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$`)

const columns = `id, type, owner_id, status, profile_id, runtime, model_identifier, reasoning_effort, model_label, prompt_version,
	input, run_seconds, expires_at, answer, error_category, traceparent, tracestate, created_at, claimed_at, finished_at`

func scan(row pgx.Row) (Record, error) {
	var record Record
	var input, answer []byte
	var runSeconds int
	err := row.Scan(&record.ID, &record.Type, &record.OwnerID, &record.Status, &record.ProfileID, &record.Runtime, &record.ModelIdentifier,
		&record.ReasoningEffort, &record.ModelLabel, &record.PromptVersion, &input, &runSeconds, &record.ExpiresAt, &answer, &record.ErrorCategory,
		&record.Traceparent, &record.Tracestate, &record.CreatedAt, &record.ClaimedAt, &record.FinishedAt)
	record.Input, record.Answer, record.RunWithin = input, answer, time.Duration(runSeconds)*time.Second
	return record, err
}

// Create queues a task and wakes the workers that wait for one. While AI is stopped, or once
// the task's group has used up its runs, the task is stored as failed instead.
func (s *Store) Create(ctx context.Context, task New) (Record, error) {
	input := []byte(`{}`)
	if task.Input != nil {
		var err error
		if input, err = json.Marshal(task.Input); err != nil {
			return Record{}, err
		}
	}
	return scan(s.db.QueryRow(ctx, `
		WITH created AS (
			INSERT INTO agent_tasks (id, type, priority, owner_id, profile_id, runtime, model_identifier, reasoning_effort, model_label,
				prompt_version, input, run_group, run_limit, run_seconds, expires_at, finish_by, traceparent, tracestate)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, NULLIF($13::integer, 0), $14, now() + $15::interval,
				now() + NULLIF($16::interval, interval '0'), $17, $18)
			RETURNING *
		), announced AS (
			SELECT pg_notify('`+ReadyChannel+`', type) AS sent FROM created WHERE status = 'queued'
		)
		SELECT `+columns+` FROM created LEFT JOIN announced ON true`,
		task.ID, task.Type, task.Priority, task.OwnerID, task.ProfileID, task.Runtime, task.ModelIdentifier, task.ReasoningEffort, task.ModelLabel,
		task.PromptVersion, input, task.RunGroup, task.RunLimit, max(1, int(task.RunWithin.Seconds())), task.StartWithin.String(),
		task.FinishWithin.String(), task.Traceparent, task.Tracestate))
}

// overdue closes a task whose time has passed. Its answer, if one still comes, is refused.
const overdue = `UPDATE agent_tasks SET status = 'failed', finished_at = now(),
	error_category = CASE status WHEN 'queued' THEN '` + CategoryQueueTimeout + `' ELSE '` + CategoryTimeout + `' END
	WHERE status IN ('queued', 'running') AND expires_at <= now()`

// Get returns a task, closing it first if its time has passed.
func (s *Store) Get(ctx context.Context, id string) (Record, error) {
	if !idPattern.MatchString(id) {
		return Record{}, ErrNotFound
	}
	if _, err := s.db.Exec(ctx, overdue+` AND id = $1`, id); err != nil {
		return Record{}, err
	}
	record, err := scan(s.db.QueryRow(ctx, `SELECT `+columns+` FROM agent_tasks WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return record, err
}

// Open returns the owner's oldest task of a type that still waits or runs, or ErrNotFound.
func (s *Store) Open(ctx context.Context, taskType, ownerID string) (Record, error) {
	// Closing overdue tasks first waits for a claim that is just starting one of them.
	if _, err := s.db.Exec(ctx, overdue+` AND type = $1 AND owner_id = $2`, taskType, ownerID); err != nil {
		return Record{}, err
	}
	record, err := scan(s.db.QueryRow(ctx, `SELECT `+columns+` FROM agent_tasks
		WHERE status IN ('queued', 'running') AND type = $1 AND owner_id = $2 ORDER BY created_at, id LIMIT 1`, taskType, ownerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return record, err
}

// Claim starts the next task the worker can run, or returns ErrNone. It never starts a task
// twice: a run that ends without a report leaves its task to fail when its time has passed.
func (s *Store) Claim(ctx context.Context, worker Worker) (Record, error) {
	// Rows that another connection is changing are left to it, so sweeps cannot deadlock.
	if _, err := s.db.Exec(ctx, overdue+` AND id IN (SELECT id FROM agent_tasks
		WHERE status IN ('queued', 'running') AND expires_at <= now() FOR UPDATE SKIP LOCKED)`); err != nil {
		return Record{}, err
	}
	record, err := scan(s.db.QueryRow(ctx, `
		UPDATE agent_tasks SET status = 'running', worker_id = $1, claimed_at = now(),
			expires_at = LEAST(now() + run_seconds * interval '1 second', finish_by)
		WHERE id = (
			SELECT id FROM agent_tasks WHERE status = 'queued' AND expires_at > now() AND type = ANY($2) AND profile_id = ANY($3) AND runtime = $4
			ORDER BY priority DESC, created_at, id FOR UPDATE SKIP LOCKED LIMIT 1
		)
		RETURNING `+columns, worker.ID, worker.Types, worker.ProfileIDs, worker.Runtime))
	// The run limit closes a task as it is claimed.
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && record.Status != StatusRunning) {
		return Record{}, ErrNone
	}
	return record, err
}

// Answer stores a checked answer. It returns false when the task is closed, unless it was
// closed by the same answer.
func (s *Store) Answer(ctx context.Context, id string, answer any) (bool, error) {
	encoded, err := json.Marshal(answer)
	if err != nil || !idPattern.MatchString(id) {
		return false, err
	}
	tag, err := s.db.Exec(ctx, `UPDATE agent_tasks SET status = 'succeeded', answer = $2, finished_at = COALESCE(finished_at, now())
		WHERE id = $1 AND ((status = 'running' AND expires_at > now()) OR (status = 'succeeded' AND answer = $2::jsonb))`, id, encoded)
	return tag.RowsAffected() == 1, err
}

// Reject counts an invalid answer. At the limit it closes the task with the category and
// returns true.
func (s *Store) Reject(ctx context.Context, id string, limit int, category string) (closed bool, err error) {
	if !idPattern.MatchString(id) {
		return false, nil
	}
	err = s.db.QueryRow(ctx, `UPDATE agent_tasks SET invalid_answers = invalid_answers + 1,
		status = CASE WHEN invalid_answers + 1 >= $2 THEN 'failed' ELSE status END,
		error_category = CASE WHEN invalid_answers + 1 >= $2 THEN $3 ELSE error_category END,
		finished_at = CASE WHEN invalid_answers + 1 >= $2 THEN now() ELSE finished_at END
		WHERE id = $1 AND status = 'running' AND expires_at > now()
		RETURNING status = 'failed'`, id, limit, category).Scan(&closed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return closed, err
}

// Close ends the tasks that are still open, for a creator that no longer waits for their
// answers. When an answer arrives at the same moment only one of the two counts, and Close
// returns after that is settled: a task then has its answer or never gets one.
func (s *Store) Close(ctx context.Context, category string, ids ...string) error {
	_, err := s.db.Exec(ctx, `UPDATE agent_tasks SET status = 'failed', error_category = $1, finished_at = now()
		WHERE id = ANY($2::uuid[]) AND status IN ('queued', 'running')`, category, ids)
	return err
}

// Expire closes those of the tasks whose time has passed. It first waits for a claim that is
// just starting one of them, which then keeps running.
func (s *Store) Expire(ctx context.Context, ids ...string) error {
	_, err := s.db.Exec(ctx, overdue+` AND id = ANY($1::uuid[])`, ids)
	return err
}

// ContextServed records when a running task's model first read what it has to work with.
func (s *Store) ContextServed(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return nil
	}
	_, err := s.db.Exec(ctx, `UPDATE agent_tasks SET context_served_at = now() WHERE id = $1 AND status = 'running' AND context_served_at IS NULL`, id)
	return err
}

// Finish records the end of a run and frees its CLI slot. A task that is still open has no
// accepted answer, so it fails: with the report's category, or as timed out after its time.
// Repeating a report is harmless. A task of another runtime than the worker's is not found.
func (s *Store) Finish(ctx context.Context, id, runtime string, report Report) (Record, error) {
	if !idPattern.MatchString(id) {
		return Record{}, ErrNotFound
	}
	usage, err := json.Marshal(report.Usage)
	if err != nil {
		return Record{}, err
	}
	if report.Metadata == nil {
		report.Metadata = map[string]any{}
	}
	metadata, err := json.Marshal(report.Metadata)
	if err != nil {
		return Record{}, err
	}
	if report.Category == "" {
		report.Category = CategoryNoSubmission
	}
	record, err := scan(s.db.QueryRow(ctx, `UPDATE agent_tasks SET usage = $2, metadata = metadata || $3::jsonb,
		model_label = COALESCE(NULLIF($4, ''), model_label),
		error_category = CASE WHEN status <> 'running' THEN error_category WHEN expires_at <= now() THEN '`+CategoryTimeout+`' ELSE $5 END,
		status = CASE status WHEN 'running' THEN 'failed' ELSE status END,
		finished_at = COALESCE(finished_at, now()), reported_at = COALESCE(reported_at, now())
		WHERE id = $1 AND claimed_at IS NOT NULL AND runtime = $6
		RETURNING `+columns, id, usage, metadata, report.Model, report.Category, runtime))
	if errors.Is(err, pgx.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	return record, err
}
