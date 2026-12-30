// Stores background requests, enforces per-account quotas and idempotency, and hands the
// writing to an agent task with the same ID.

package repo

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/prompts"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/faction"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/generation"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
)

// Postgres needs transactions: admission serializes each account inside one.
type Postgres struct{ db postgres.Pool }

func NewPostgres(db postgres.Pool) *Postgres { return &Postgres{db: db} }

// uuidPattern guards lookups so the uuid primary key is compared directly, and so a
// malformed ID reads as "not found" rather than a database cast error.
var uuidPattern = regexp.MustCompile(`^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$`)

// record reads a request's own row, without its task.
func record(ctx context.Context, db postgres.DBTX, condition string, args ...any) (generation.Job, error) {
	var j generation.Job
	var input []byte
	err := db.QueryRow(ctx, `SELECT id,actor_id,input,created_at FROM faction_background_generations WHERE `+condition, args...).Scan(&j.ID, &j.ActorID, &input, &j.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, generation.ErrNotFound
	}
	if err != nil {
		return j, err
	}
	return j, json.Unmarshal(input, &j.Input)
}

// withTask completes a request with the state of its task.
func withTask(ctx context.Context, db postgres.DBTX, j generation.Job) (generation.Job, error) {
	task, err := tasks.NewStore(db).Get(ctx, j.ID)
	if err != nil {
		return j, fmt.Errorf("read the task of background request %s: %w", j.ID, err)
	}
	return describe(j, task)
}

func describe(j generation.Job, task tasks.Record) (generation.Job, error) {
	j.ProfileID, j.ModelLabel, j.PromptVersion = task.ProfileID, task.ModelLabel, task.PromptVersion
	j.Status, j.ErrorCategory = task.Status, task.ErrorCategory
	// A request that no worker took is expired rather than failed: no model has run.
	if task.ErrorCategory == tasks.CategoryQueueTimeout {
		j.Status = "expired"
	}
	j.StartedAt, j.FinishedAt, j.ExpiresAt, j.ExecutionSeconds = task.ClaimedAt, task.FinishedAt, task.ExpiresAt, int(task.RunWithin.Seconds())
	if len(task.Answer) == 0 {
		return j, nil
	}
	var written answer
	err := json.Unmarshal(task.Answer, &written)
	j.Background = written.Background
	return j, err
}

// answer is what the task stores once the model has submitted a valid background.
type answer struct {
	Background string `json:"background"`
}

func (p *Postgres) begin(ctx context.Context, actor string) (pgx.Tx, error) {
	tx, err := p.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO faction_generation_accounts(actor_id) VALUES($1) ON CONFLICT DO NOTHING`, actor); err == nil {
		_, err = tx.Exec(ctx, `SELECT actor_id FROM faction_generation_accounts WHERE actor_id=$1 FOR UPDATE`, actor)
	}
	if err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}
func quota(ctx context.Context, tx postgres.DBTX, actor string, c generation.Config) (generation.Options, error) {
	var o generation.Options
	var count int
	var last *time.Time
	var now time.Time
	err := tx.QueryRow(ctx, `SELECT now(),last_admitted_at FROM faction_generation_accounts WHERE actor_id=$1`, actor).Scan(&now, &last)
	if err != nil {
		return o, err
	}
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	o.ResetAt = day.Add(24 * time.Hour)
	o.RetryAt = now
	err = tx.QueryRow(ctx, `SELECT count(*) FROM faction_background_generations WHERE actor_id=$1 AND created_at >=$2`, actor, day).Scan(&count)
	if err != nil {
		return o, err
	}
	o.Remaining = max(0, c.DailyAllowance-count)
	if last != nil && last.Add(c.Cooldown).After(o.RetryAt) {
		o.RetryAt = last.Add(c.Cooldown)
	}
	if o.Remaining == 0 && o.ResetAt.After(o.RetryAt) {
		o.RetryAt = o.ResetAt
	}
	active, err := tasks.NewStore(tx).Open(ctx, generation.TaskType, actor)
	if errors.Is(err, tasks.ErrNotFound) {
		return o, nil
	}
	o.ActiveJobID = active.ID
	if err == nil && active.ExpiresAt.After(o.RetryAt) {
		o.RetryAt = active.ExpiresAt
	}
	return o, err
}
func (p *Postgres) Options(ctx context.Context, actor string, c generation.Config) (generation.Options, error) {
	tx, err := p.begin(ctx, actor)
	if err != nil {
		return generation.Options{}, err
	}
	defer tx.Rollback(ctx)
	o, err := quota(ctx, tx, actor, c)
	if err != nil {
		return o, err
	}
	return o, tx.Commit(ctx)
}
func (p *Postgres) Admit(ctx context.Context, actor, key string, input generation.Input, c generation.Config, model generation.Admission) (generation.Job, generation.Options, error) {
	input, err := input.Normalized()
	if err != nil || strings.TrimSpace(key) == "" || len(key) > 200 || strings.TrimSpace(model.ProfileID) == "" || (model.Runtime != "api" && model.Runtime != "cli") {
		return generation.Job{}, generation.Options{}, generation.ErrInvalid
	}
	raw, _ := json.Marshal(input)
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	tx, err := p.begin(ctx, actor)
	if err != nil {
		return generation.Job{}, generation.Options{}, err
	}
	defer tx.Rollback(ctx)
	var storedHash string
	var id string
	err = tx.QueryRow(ctx, `SELECT id,input_hash FROM faction_background_generations WHERE actor_id=$1 AND idempotency_key=$2`, actor, key).Scan(&id, &storedHash)
	if err == nil {
		return existingAdmission(ctx, tx, id, hash, storedHash)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return generation.Job{}, generation.Options{}, err
	}
	o, err := admissionQuota(ctx, tx, actor, c)
	if err != nil {
		return generation.Job{}, o, err
	}
	id, err = newGenerationID()
	if err != nil {
		return generation.Job{}, o, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO faction_background_generations(id,actor_id,idempotency_key,input_hash,input) VALUES($1,$2,$3,$4,$5)`, id, actor, key, hash, raw); err != nil {
		return generation.Job{}, o, err
	}
	task, err := tasks.NewStore(tx).Create(ctx, tasks.New{
		ID: id, Type: generation.TaskType, OwnerID: actor, ProfileID: model.ProfileID, Runtime: model.Runtime, ModelLabel: model.ModelLabel,
		PromptVersion: prompts.GenerationVersion, StartWithin: c.QueueTimeout, RunWithin: c.ExecutionTimeout,
	})
	if err != nil {
		return generation.Job{}, o, err
	}
	// The task is closed at once while AI is stopped. The request is then not kept either.
	if task.Status == tasks.StatusFailed {
		return generation.Job{}, o, generation.ErrLimited
	}
	j, err := describe(generation.Job{ID: id, ActorID: actor, Input: input, CreatedAt: task.CreatedAt}, task)
	if err != nil {
		return j, o, err
	}
	if _, err = tx.Exec(ctx, `UPDATE faction_generation_accounts SET last_admitted_at=now() WHERE actor_id=$1`, actor); err != nil {
		return j, o, err
	}
	return j, o, tx.Commit(ctx)
}
func admissionQuota(ctx context.Context, tx pgx.Tx, actor string, c generation.Config) (generation.Options, error) {
	o, err := quota(ctx, tx, actor, c)
	if err != nil {
		return o, err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, `SELECT now()`).Scan(&now); err != nil {
		return o, err
	}
	if o.Remaining == 0 || o.ActiveJobID != "" || o.RetryAt.After(now) {
		if err = tx.Commit(ctx); err != nil {
			return o, err
		}
		return o, generation.ErrLimited
	}
	return o, nil
}

func newGenerationID() (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 15) | 64
	bytes[8] = (bytes[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", bytes[:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:]), nil
}

func (p *Postgres) Get(ctx context.Context, actor, id string) (generation.Job, error) {
	if !uuidPattern.MatchString(id) {
		return generation.Job{}, generation.ErrNotFound
	}
	j, err := record(ctx, p.db, `id=$1 AND actor_id=$2`, id, actor)
	if err != nil {
		return j, err
	}
	return withTask(ctx, p.db, j)
}

func (p *Postgres) Draft(ctx context.Context, id string) (generation.Input, error) {
	task, err := tasks.NewStore(p.db).Get(ctx, id)
	if errors.Is(err, tasks.ErrNotFound) || (err == nil && task.Status != tasks.StatusRunning) {
		return generation.Input{}, generation.ErrNotFound
	}
	if err != nil {
		return generation.Input{}, err
	}
	j, err := record(ctx, p.db, `id=$1`, id)
	return j.Input, err
}

func (p *Postgres) Submit(ctx context.Context, id, background string) (bool, error) {
	background = strings.TrimSpace(background)
	if background == "" || utf8.RuneCountInString(background) > faction.MaxBackgroundLength {
		if _, err := tasks.NewStore(p.db).Reject(ctx, id, generation.InvalidSubmissionLimit, "invalid_output"); err != nil {
			return false, err
		}
		return false, generation.ErrInvalid
	}
	return tasks.NewStore(p.db).Answer(ctx, id, answer{Background: background})
}

func existingAdmission(ctx context.Context, tx pgx.Tx, id, hash, storedHash string) (generation.Job, generation.Options, error) {
	if hash != storedHash {
		return generation.Job{}, generation.Options{}, generation.ErrConflict
	}
	j, err := record(ctx, tx, `id=$1`, id)
	if err == nil {
		j, err = withTask(ctx, tx, j)
	}
	if err != nil {
		return j, generation.Options{}, err
	}
	return j, generation.Options{}, tx.Commit(ctx)
}
