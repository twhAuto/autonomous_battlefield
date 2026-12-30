// Exercises decisions against PostgreSQL together with the agent tasks that ask models for
// plans: from the request to the settled plan, every way a decision ends, and who wins when an
// answer and the engine's deadline meet.

package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	battleservice "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

var fallbackPlan = controller.PlanProposal{Name: "fallback"}

// decisionBench is a running battle in a private schema, whose limits a test may change.
type decisionBench struct {
	*testing.T
	ctx      context.Context
	db       *pgxpool.Pool
	repo     *Postgres
	battleID string
}

func newDecisionBench(t *testing.T) *decisionBench {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("decisions_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	location, err := url.Parse(raw)
	if err != nil {
		t.Fatal("test database URL is not a URL")
	}
	query := location.Query()
	query.Set("search_path", schema)
	location.RawQuery = query.Encode()
	if _, err := postgres.Migrate(ctx, location.String(), migrations.Files, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	db, err := pgxpool.New(ctx, location.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	b := &decisionBench{T: t, ctx: ctx, db: db, repo: NewPostgres(db)}
	b.battleID = b.battle(nil)
	return b
}

// battle starts another battle, changed as asked.
func (b *decisionBench) battle(change func(*battleservice.CreateBattleParams)) string {
	b.Helper()
	scenario := repositoryTestScenario()
	params := battleservice.CreateBattleParams{ID: randomUUID(b.T), ScenarioID: scenario.ID, ScenarioDigest: "digest", ScenarioSnapshot: scenario, RequestedTicks: 2}
	if change != nil {
		change(&params)
	}
	if err := b.repo.CreateBattle(b.ctx, params); err != nil {
		b.Fatal(err)
	}
	if _, err := b.repo.ClaimBattle(b.ctx, "engine", time.Minute, 3); err != nil {
		b.Fatal(err)
	}
	return params.ID
}

func (b *decisionBench) exec(query string, args ...any) {
	b.Helper()
	if _, err := b.db.Exec(b.ctx, query, args...); err != nil {
		b.Fatal(err)
	}
}

// params asks an API model for the plan of a new faction's window.
func (b *decisionBench) params() ai.CreateDecisionParams {
	return ai.CreateDecisionParams{
		ID: randomUUID(b.T), BattleID: b.battleID, Attempt: 1, FactionID: randomUUID(b.T), TargetTick: 10, ControllerType: ai.ControllerModel,
		ProfileID: "profile", Provider: "anthropic", Runtime: "api", ModelIdentifier: "model", ReasoningEffort: "low",
		PromptVersion: "prompt", ToolSchemaVersion: ai.ToolSchema, ObservationHash: "same", Traceparent: "parent", Tracestate: "state", Timeout: time.Minute,
		Observation: ai.DecisionContext{SchemaVersion: ai.ContextSchema, FactionName: "Northwind", Background: "Old roots", Doctrine: "Defend"},
	}
}

func (b *decisionBench) open(params ai.CreateDecisionParams) ai.DecisionRecord {
	b.Helper()
	record, err := b.repo.CreateOrReuseDecision(b.ctx, params)
	if err != nil {
		b.Fatal(err)
	}
	return record
}

func (b *decisionBench) claim() (tasks.Record, error) {
	return tasks.NewStore(b.db).Claim(b.ctx, tasks.Worker{ID: "worker", Types: []string{jobs.DecisionType}, ProfileIDs: []string{"profile"}})
}

// running opens a decision that a worker has claimed.
func (b *decisionBench) running() ai.DecisionRecord {
	b.Helper()
	record := b.open(b.params())
	if task, err := b.claim(); err != nil || task.ID != record.ID {
		b.Fatalf("claimed %s, want %s: %v", task.ID, record.ID, err)
	}
	return record
}

func (b *decisionBench) submit(id, key, name string) ai.SubmissionResult {
	b.Helper()
	result, err := b.repo.SubmitDecisionPlan(b.ctx, ai.PlanSubmission{RequestID: id, IdempotencyKey: key, ExpectedVersion: 1, TargetTick: 10, Plan: controller.PlanProposal{Name: name}})
	if err != nil {
		b.Fatal(err)
	}
	return result
}

func (b *decisionBench) finish(id string, report tasks.Report) {
	b.Helper()
	if _, err := tasks.NewStore(b.db).Finish(b.ctx, id, report); err != nil {
		b.Fatal(err)
	}
}

func (b *decisionBench) get(id string) ai.DecisionRecord {
	b.Helper()
	record, err := b.repo.GetDecision(b.ctx, id)
	if err != nil {
		b.Fatal(err)
	}
	return record
}

func (b *decisionBench) settle(id string) ai.DecisionRecord {
	b.Helper()
	record, err := b.repo.SettleDecision(b.ctx, id, fallbackPlan, "previous_plan")
	if err != nil {
		b.Fatal(err)
	}
	return record
}

func (b *decisionBench) requirePending(want int) {
	b.Helper()
	if got, err := b.repo.CountPendingWindowDecisions(b.ctx, b.battleID, 1, 10); err != nil || got != want {
		b.Fatalf("%d decisions pending, want %d: %v", got, want, err)
	}
}

func planName(record ai.DecisionRecord) string {
	if record.ResolvedPlan == nil {
		return ""
	}
	return record.ResolvedPlan.Name
}

func TestModelDecisionFromTheRequestToTheSettledPlan(t *testing.T) {
	b := newDecisionBench(t)
	b.exec(`UPDATE battle_runs SET owner_id = 'player' WHERE id = $1`, b.battleID)
	params := b.params()
	opened := b.open(params)
	if opened.Status != "pending" || opened.ClaimedAt != nil || opened.ReasoningEffort != "low" {
		t.Fatalf("opened: %+v", opened)
	}
	if again := b.open(params); again.ID != opened.ID || again.Status != "pending" {
		t.Fatalf("opened again: %+v", again)
	}
	b.requirePending(1)

	b.requireTask(opened.ID, params)
	if record := b.get(opened.ID); record.Status != "running" || record.ClaimedAt == nil {
		t.Fatalf("claimed: %+v", record)
	}
	b.requireFirstContextRead(opened.ID)

	if result := b.submit(opened.ID, "once", "advance"); !result.Accepted {
		t.Fatalf("submission: %+v", result)
	}
	b.requirePending(0)
	// Until the other factions have answered, the window is open and the task holds the plan.
	answered := b.get(opened.ID)
	if answered.Status != "accepted" || planName(answered) != "advance" || answered.ResolvedAt == nil || answered.RunnerCompletedAt != nil {
		t.Fatalf("answered: %+v", answered)
	}
	time.Sleep(2 * time.Millisecond)
	settled := b.settle(opened.ID)
	if settled.Status != "accepted" || planName(settled) != "advance" || settled.FallbackSource != "" || settled.ErrorCategory != "" || !settled.ResolvedAt.Equal(*answered.ResolvedAt) {
		t.Fatalf("settled: %+v", settled)
	}
	if again := b.settle(opened.ID); planName(again) != "advance" || again.Version != settled.Version {
		t.Fatalf("settled twice: %+v", again)
	}

	b.finish(opened.ID, tasks.Report{Usage: agents.Usage{Requests: 1, InputTokens: 7}, Metadata: map[string]any{"cliProcessStartMs": 1}})
	done := b.get(opened.ID)
	if done.RunnerCompletedAt == nil || !done.ResolvedAt.Equal(*answered.ResolvedAt) || done.Usage.InputTokens != 7 || done.ProviderMetadata["cliProcessStartMs"] != 1.0 {
		t.Fatalf("reported: %+v", done)
	}
}

// requireTask claims the decision's task and checks what it asks for.
func (b *decisionBench) requireTask(id string, params ai.CreateDecisionParams) {
	b.Helper()
	task, err := b.claim()
	if err != nil {
		b.Fatal(err)
	}
	var input jobs.DecisionInput
	if err := json.Unmarshal(task.Input, &input); err != nil {
		b.Fatal(err)
	}
	if want := (jobs.DecisionInput{BattleID: b.battleID, Attempt: 1, FactionID: params.FactionID, TargetTick: 10, FactionName: "Northwind", Background: "Old roots", Doctrine: "Defend"}); input != want {
		b.Errorf("input %+v, want %+v", input, want)
	}
	if task.ID != id || task.OwnerID != "player" || task.ModelIdentifier != "model" || task.ReasoningEffort != "low" || task.PromptVersion != "prompt" ||
		task.Traceparent != "parent" || task.Tracestate != "state" || !task.ExpiresAt.Equal(task.ClaimedAt.Add(time.Minute)) {
		b.Errorf("task %+v", task)
	}
}

func (b *decisionBench) requireFirstContextRead(id string) {
	b.Helper()
	var served *time.Time
	for range 2 {
		if err := b.repo.RecordDecisionContextServed(b.ctx, id); err != nil {
			b.Fatal(err)
		}
		record := b.get(id)
		if record.ContextServedAt == nil || (served != nil && !record.ContextServedAt.Equal(*served)) {
			b.Fatalf("context served at %v, first at %v", record.ContextServedAt, served)
		}
		served = record.ContextServedAt
	}
}

func TestEveryWayADecisionEndsWithoutAPlan(t *testing.T) {
	b := newDecisionBench(t)
	for name, tc := range map[string]struct {
		end func(id string)
		// status and category are what readers see before the engine has settled the decision,
		// and settled is the category afterwards.
		status, category, settled string
	}{
		"deadline":            {func(string) {}, "running", "", "timeout"},
		"run failed":          {func(id string) { b.finish(id, tasks.Report{Category: "provider"}) }, "failed", "provider", "provider"},
		"run gave no plan":    {func(id string) { b.finish(id, tasks.Report{}) }, "failed", "plan_not_submitted", "plan_not_submitted"},
		"three invalid plans": {b.rejectToTheLimit, "failed", "validation_limit", "validation_limit"},
		"budget spent":        {func(id string) { b.close(id, tasks.CategoryRunLimit) }, "failed", "decision_budget", "decision_budget"},
		"nobody took it":      {func(id string) { b.close(id, tasks.CategoryQueueTimeout) }, "failed", "timeout", "timeout"},
	} {
		id := b.running().ID
		tc.end(id)
		b.requireDecision(name, id, tc.status, tc.category, "")
		if settled := b.settle(id); settled.FallbackSource != "previous_plan" || settled.ResolvedAt == nil {
			t.Errorf("%s: settled %+v", name, settled)
		}
		b.requireDecision(name+", settled", id, "fallback", tc.settled, "fallback")
		if late := b.submit(id, "late", "advance"); late.Accepted || late.Status != "failed" || len(late.Errors) != 1 {
			t.Errorf("%s: late plan %+v", name, late)
		}
		// The report of a run that ends after the fallback keeps why the engine fell back.
		b.finish(id, tasks.Report{Category: "cli", Usage: agents.Usage{Requests: 2}})
		b.requireDecision(name+", reported", id, "fallback", tc.settled, "fallback")
		if usage := b.get(id).Usage; usage.Requests != 2 {
			t.Errorf("%s: usage %+v", name, usage)
		}
	}
}

func (b *decisionBench) requireDecision(name, id, status, category, plan string) {
	b.Helper()
	if record := b.get(id); record.Status != status || record.ErrorCategory != category || planName(record) != plan {
		b.Errorf("%s: %s %q with plan %q, want %s %q with plan %q", name, record.Status, record.ErrorCategory, planName(record), status, category, plan)
	}
}

func (b *decisionBench) close(id, category string) {
	b.Helper()
	if err := tasks.NewStore(b.db).Close(b.ctx, category, id); err != nil {
		b.Fatal(err)
	}
}

func (b *decisionBench) rejectToTheLimit(id string) {
	b.Helper()
	for n := range ai.InvalidSubmissionLimit {
		if closed, err := b.repo.RejectDecisionPlan(b.ctx, id); err != nil || closed != (n == ai.InvalidSubmissionLimit-1) {
			b.Errorf("invalid plan %d: closed %t, %v", n+1, closed, err)
		}
	}
}

func TestASubmissionCountsOnce(t *testing.T) {
	b := newDecisionBench(t)
	id := b.running().ID
	if first := b.submit(id, "once", "advance"); !first.Accepted {
		t.Fatalf("first: %+v", first)
	}
	if repeated := b.submit(id, "once", "advance, reworded"); !repeated.Accepted {
		t.Errorf("same key: %+v", repeated)
	}
	if other := b.submit(id, "twice", "retreat"); other.Accepted || other.Status != "accepted" || other.Errors[0].Code != "conflict" {
		t.Errorf("another plan: %+v", other)
	}
	if record := b.settle(id); planName(record) != "advance" {
		t.Errorf("plan %q", planName(record))
	}
	if _, err := b.repo.SubmitDecisionPlan(b.ctx, ai.PlanSubmission{RequestID: randomUUID(t)}); !errors.Is(err, ai.ErrDecisionNotFound) {
		t.Errorf("unknown decision: %v", err)
	}
	if _, err := b.repo.SettleDecision(b.ctx, randomUUID(t), fallbackPlan, "previous_plan"); !errors.Is(err, ai.ErrDecisionNotFound) {
		t.Errorf("settled an unknown decision: %v", err)
	}
}

// The plan that the engine plays must be the stored one, whoever comes first. Submission and
// settlement use connections of their own.
func TestOnlyOneOfAnAnswerAndTheFallbackWins(t *testing.T) {
	b := newDecisionBench(t)
	b.battleID = b.battle(func(params *battleservice.CreateBattleParams) { params.DecisionBudgetExempt = true })
	won := map[bool]int{}
	for round := range 300 {
		id := b.running().ID
		var submitted ai.SubmissionResult
		var played ai.DecisionRecord
		var submitErr, settleErr error
		start := make(chan struct{})
		var both sync.WaitGroup
		both.Go(func() {
			<-start
			time.Sleep(rand.N(1500 * time.Microsecond)) // settling needs one round trip more
			submitted, submitErr = b.repo.SubmitDecisionPlan(b.ctx, ai.PlanSubmission{RequestID: id, IdempotencyKey: "once", ExpectedVersion: 1, TargetTick: 10, Plan: controller.PlanProposal{Name: "advance"}})
		})
		both.Go(func() {
			<-start
			time.Sleep(rand.N(300 * time.Microsecond))
			played, settleErr = b.repo.SettleDecision(b.ctx, id, fallbackPlan, "previous_plan")
		})
		close(start)
		both.Wait()
		if submitErr != nil || settleErr != nil {
			t.Fatal(submitErr, settleErr)
		}
		want, status := "fallback", "fallback"
		if submitted.Accepted {
			want, status = "advance", "accepted"
		}
		stored := b.get(id)
		if planName(played) != want || played.Status != status || planName(stored) != want || stored.Status != status {
			t.Fatalf("round %d: the model was told %t, the engine played %q (%s), stored is %q (%s)", round, submitted.Accepted, planName(played), played.Status, planName(stored), stored.Status)
		}
		won[submitted.Accepted]++
	}
	t.Logf("the answer won %d times, the fallback %d times", won[true], won[false])
}

// These hold one side's transaction open, so that both orders happen for certain.
func TestAnAnswerAndTheFallbackWaitForEachOther(t *testing.T) {
	b := newDecisionBench(t)
	hold := func(work func(tx pgx.Tx) error) pgx.Tx {
		t.Helper()
		tx, err := b.db.Begin(b.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := work(tx); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	release := func(tx pgx.Tx, waiting <-chan struct{}) {
		t.Helper()
		b.waitForLock()
		if err := tx.Commit(b.ctx); err != nil {
			t.Fatal(err)
		}
		<-waiting
	}

	answered := b.running().ID
	tx := hold(func(tx pgx.Tx) error {
		stored, err := tasks.NewStore(tx).Answer(b.ctx, answered, decisionAnswer{IdempotencyKey: "once", Plan: controller.PlanProposal{Name: "advance"}})
		if !stored {
			t.Error("the answer was refused")
		}
		return err
	})
	var played ai.DecisionRecord
	done := make(chan struct{})
	go func() {
		defer close(done)
		played = b.settle(answered)
	}()
	release(tx, done)
	if played.Status != "accepted" || planName(played) != "advance" {
		t.Errorf("the engine missed an answer that was being stored: %+v", played)
	}

	closed := b.running().ID
	tx = hold(func(tx pgx.Tx) error { return tasks.NewStore(tx).Close(b.ctx, tasks.CategoryTimeout, closed) })
	var submitted ai.SubmissionResult
	done = make(chan struct{})
	go func() {
		defer close(done)
		submitted = b.submit(closed, "once", "advance")
	}()
	release(tx, done)
	if submitted.Accepted {
		t.Error("a plan was accepted after the engine had closed the decision")
	}
}

// waitForLock returns once a statement of this test's database waits for another's lock.
func (b *decisionBench) waitForLock() {
	b.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		var waiting bool
		if err := b.db.QueryRow(b.ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_stat_activity a USING (pid)
			WHERE NOT l.granted AND a.query LIKE '%agent_tasks%' AND a.datname = current_database())`).Scan(&waiting); err != nil {
			b.Fatal(err)
		}
		if waiting {
			return
		}
	}
	b.Error("nothing waited for the open transaction")
}

func TestARetriedBattleReusesWhatWasDecided(t *testing.T) {
	b := newDecisionBench(t)
	accepted, answered, fell, failed := b.params(), b.params(), b.params(), b.params()
	for _, params := range []ai.CreateDecisionParams{accepted, answered, fell, failed} {
		b.open(params)
		if _, err := b.claim(); err != nil {
			t.Fatal(err)
		}
	}
	b.submit(accepted.ID, "once", "advance")
	b.settle(accepted.ID)
	b.submit(answered.ID, "once", "hold") // the engine died before it could settle this one
	b.settle(fell.ID)
	b.finish(failed.ID, tasks.Report{Category: "provider"})
	scripted := b.params()
	scripted.ControllerType, scripted.Runtime, scripted.Plan = ai.ControllerScripted, "", &controller.PlanProposal{Name: "script"}
	b.requireReuse("scripted at first", scripted, "script", "")

	for name, tc := range map[string]struct {
		params       ai.CreateDecisionParams
		plan, source string
	}{
		"accepted plan":   {accepted, "advance", "retry_reuse"},
		"answer in time":  {answered, "hold", "retry_reuse"},
		"fallback":        {fell, "fallback", "previous_plan"},
		"scripted":        {scripted, "script", "retry_reuse"},
		"nothing decided": {failed, "", ""},
	} {
		tc.params.ID, tc.params.Attempt = randomUUID(t), 2
		b.requireReuse(name, tc.params, tc.plan, tc.source)
	}
	accepted.ID, accepted.Attempt, accepted.ReasoningEffort = randomUUID(t), 3, "high"
	b.requireReuse("another selection", accepted, "", "")
}

// requireReuse opens a decision that already has a plan from the source, or asks a model for one
// when the plan is empty.
func (b *decisionBench) requireReuse(name string, params ai.CreateDecisionParams, plan, source string) {
	b.Helper()
	status, wantTasks := "accepted", 0
	if plan == "" {
		status, wantTasks = "pending", 1
	}
	record := b.open(params)
	if record.Status != status || planName(record) != plan || record.FallbackSource != source || (record.ResolvedAt != nil) != (plan != "") {
		b.Errorf("%s: %s, plan %q from %q, resolved %v", name, record.Status, planName(record), record.FallbackSource, record.ResolvedAt)
	}
	var asked int
	if err := b.db.QueryRow(b.ctx, `SELECT count(*) FROM agent_tasks WHERE id = $1`, record.ID).Scan(&asked); err != nil || asked != wantTasks {
		b.Errorf("%s: %d tasks, want %d: %v", name, asked, wantTasks, err)
	}
}

func TestABattleHasALimitedNumberOfModelRuns(t *testing.T) {
	b := newDecisionBench(t)
	b.exec(`UPDATE runtime_policy SET decision_executions = 1`)
	exempt := b.battle(func(params *battleservice.CreateBattleParams) { params.DecisionBudgetExempt = true })
	inExemptBattle := func() ai.CreateDecisionParams {
		params := b.params()
		params.BattleID = exempt
		return params
	}
	first, second := b.open(b.params()), b.open(b.params())
	b.exec(`UPDATE agent_tasks SET created_at = created_at - interval '1 minute' WHERE id = $1`, first.ID)
	if task, err := b.claim(); err != nil || task.ID != first.ID {
		t.Fatalf("first run: %+v %v", task, err)
	}
	if _, err := b.claim(); !errors.Is(err, tasks.ErrNone) {
		t.Fatalf("second run: %v", err)
	}
	if record := b.get(second.ID); record.Status != "failed" || record.ErrorCategory != "decision_budget" || record.ClaimedAt != nil {
		t.Errorf("over the limit at the claim: %+v", record)
	}
	if record := b.open(b.params()); record.Status != "failed" || record.ErrorCategory != "ai_disabled_or_budget" {
		t.Errorf("over the limit at the start: %+v", record)
	}
	for range 2 {
		record := b.open(inExemptBattle())
		if task, err := b.claim(); err != nil || task.ID != record.ID {
			t.Errorf("run of an exempt battle: %+v %v", task, err)
		}
	}
	b.exec(`UPDATE runtime_policy SET ai_enabled = false`)
	if record := b.open(inExemptBattle()); record.Status != "failed" || record.ErrorCategory != "ai_disabled_or_budget" {
		t.Errorf("while AI is stopped: %+v", record)
	}
}

// However long a decision waits for a slot, its run ends with the window, and one too close to
// its end is not started at all.
func TestARunEndsWithTheDecisionWindow(t *testing.T) {
	b := newDecisionBench(t)
	for name, tc := range map[string]struct {
		timeout, waited time.Duration
		// remaining is what the run may use at the claim. Zero means that it does not start.
		remaining time.Duration
	}{
		"at once":                       {time.Minute, 0, time.Minute},
		"after a wait":                  {time.Minute, 40 * time.Second, 25 * time.Second},
		"too late":                      {time.Minute, 56 * time.Second, 0},
		"short timeout":                 {2 * time.Second, 0, 2 * time.Second},
		"most of a short timeout spent": {2 * time.Second, 4 * time.Second, 0},
	} {
		params := b.params()
		params.Timeout = tc.timeout
		id := b.open(params).ID
		b.exec(`UPDATE agent_tasks SET created_at = created_at - $2::interval, expires_at = expires_at - $2::interval, finish_by = finish_by - $2::interval WHERE id = $1`, id, tc.waited.String())
		task, err := b.claim()
		if tc.remaining == 0 {
			if !errors.Is(err, tasks.ErrNone) || b.get(id).ErrorCategory != "timeout" {
				t.Errorf("%s: started %+v with too little time left: %v", name, task, err)
			}
			continue
		}
		if err != nil || task.ID != id {
			t.Fatalf("%s: claimed %q: %v", name, task.ID, err)
		}
		if remaining := task.ExpiresAt.Sub(*task.ClaimedAt); remaining > tc.remaining || remaining < tc.remaining-5*time.Second {
			t.Errorf("%s: %s left for the run, want %s", name, remaining, tc.remaining)
		}
	}
	b.requirePending(3)
}

// Whatever ends a battle, or its attempt, no worker may start one of its decisions afterwards.
func TestDecisionsCloseWithTheirBattle(t *testing.T) {
	for name, end := range map[string]func(*decisionBench) error{
		"stopped": func(b *decisionBench) error { return b.repo.StopBattle(b.ctx, b.battleID) },
		"expired": func(b *decisionBench) error {
			b.exec(`UPDATE battle_runs SET created_at = now() - interval '61 minutes' WHERE id = $1`, b.battleID)
			return b.repo.ExpireBattles(b.ctx)
		},
		"requeued": func(b *decisionBench) error {
			lease := queue.Lease{BattleID: b.battleID, Attempt: 1, Owner: "engine"}
			if err := b.repo.RequeueBattle(b.ctx, lease); err != nil {
				return err
			}
			if err := b.repo.RequeueBattle(b.ctx, lease); !errors.Is(err, queue.ErrLeaseLost) {
				b.Errorf("requeued twice: %v", err)
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) { testDecisionsCloseWithTheirBattle(newDecisionBench(t), end) })
	}
}

func testDecisionsCloseWithTheirBattle(b *decisionBench, end func(*decisionBench) error) {
	answered, running := b.running().ID, b.running().ID
	b.submit(answered, "once", "advance")
	failed := b.running().ID
	b.finish(failed, tasks.Report{Category: "provider"})
	waiting := b.open(b.params()).ID
	elsewhere := b.params()
	elsewhere.BattleID = b.battle(nil)
	b.open(elsewhere)
	if err := end(b); err != nil {
		b.Fatal(err)
	}
	b.requireDecision("answered", answered, "accepted", "", "advance")
	b.requireDecision("failed", failed, "failed", "provider", "")
	b.requireDecision("running", running, "failed", ai.CategoryBattleStopped, "")
	b.requireDecision("waiting", waiting, "failed", ai.CategoryBattleStopped, "")
	b.requireDecision("of another battle", elsewhere.ID, "pending", "", "")
	if result := b.submit(running, "once", "advance"); result.Accepted {
		b.Error("a plan was accepted after the end")
	}
	// An engine that has not noticed yet must not play a fallback into the ended attempt.
	b.settle(running)
	b.requireDecision("settled after the end", running, "failed", ai.CategoryBattleStopped, "")
}
