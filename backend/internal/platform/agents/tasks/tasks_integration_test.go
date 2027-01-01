// Checks the life of a task against PostgreSQL: who may claim it and when, what closes it,
// and the limits that all tasks share.

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

// testPool uses a private, migrated schema that the tests of this package take turns on. It is
// nil without a test database.
var testPool *pgxpool.Pool

func TestMain(m *testing.M) {
	code, err := runOnTestSchema(m, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

func runOnTestSchema(m *testing.M, raw string) (int, error) {
	if raw == "" {
		return m.Run(), nil
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		return 0, err
	}
	defer admin.Close()
	schema := fmt.Sprintf("tasks_test_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		return 0, err
	}
	defer func() { _, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE") }()
	location, err := url.Parse(raw)
	if err != nil {
		return 0, err
	}
	query := location.Query()
	query.Set("search_path", schema)
	location.RawQuery = query.Encode()
	if _, err = postgres.Migrate(ctx, location.String(), migrations.Files, 5*time.Second); err != nil {
		return 0, err
	}
	if testPool, err = pgxpool.New(ctx, location.String()); err != nil {
		return 0, err
	}
	defer testPool.Close()
	return m.Run(), nil
}

// testStore is a store without tasks, under the default limits.
type testStore struct {
	*Store
	t    *testing.T
	pool *pgxpool.Pool
	made int
}

func newTestStore(t *testing.T) *testStore {
	t.Helper()
	if testPool == nil {
		t.Skip("TEST_DATABASE_URL required")
	}
	s := &testStore{Store: NewStore(testPool), t: t, pool: testPool}
	s.exec(`TRUNCATE agent_tasks, agent_execution_leases`)
	s.exec(`UPDATE runtime_policy SET ai_enabled = DEFAULT, cli_concurrency = DEFAULT`)
	return s
}

func (s *testStore) exec(query string, args ...any) {
	s.t.Helper()
	if _, err := s.pool.Exec(context.Background(), query, args...); err != nil {
		s.t.Fatal(err)
	}
}

// create stores an API task of type "summary", changed as asked.
func (s *testStore) create(change func(*New)) Record {
	s.t.Helper()
	s.made++
	task := New{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", s.made), Type: "summary", OwnerID: "owner", ProfileID: "profile", Runtime: "api", StartWithin: time.Minute, RunWithin: time.Minute}
	if change != nil {
		change(&task)
	}
	record, err := s.Create(context.Background(), task)
	if err != nil {
		s.t.Fatal(err)
	}
	// The oldest task is claimed first. Keep the order of creation when the clock is set back in between.
	if err := s.pool.QueryRow(context.Background(), `UPDATE agent_tasks SET created_at = GREATEST(created_at,
		(SELECT max(created_at) + interval '1 microsecond' FROM agent_tasks WHERE id <> $1)) WHERE id = $1 RETURNING created_at`, task.ID).Scan(&record.CreatedAt); err != nil {
		s.t.Fatal(err)
	}
	return record
}

var (
	summaries    = Worker{ID: "worker", Runtime: "api", Types: []string{"summary"}, ProfileIDs: []string{"profile"}}
	cliSummaries = Worker{ID: "cli-worker", Runtime: "cli", Types: []string{"summary"}, ProfileIDs: []string{"profile"}}
)

// claim requires the worker to get exactly this task, or none when id is empty.
func (s *testStore) claim(worker Worker, id string) Record {
	s.t.Helper()
	record, err := s.Claim(context.Background(), worker)
	if id == "" && errors.Is(err, ErrNone) {
		return record
	}
	if err != nil || record.ID != id {
		s.t.Fatalf("claimed %q (%v), want %q", record.ID, err, id)
	}
	return record
}

func (s *testStore) require(id, status, category string) Record {
	s.t.Helper()
	record, err := s.Get(context.Background(), id)
	if err != nil || record.Status != status || record.ErrorCategory != category {
		s.t.Fatalf("task is %s %q (%v), want %s %q", record.Status, record.ErrorCategory, err, status, category)
	}
	return record
}

// passTime makes the task's time run out.
func (s *testStore) passTime(id string) {
	s.t.Helper()
	s.exec(`UPDATE agent_tasks SET expires_at = now() - interval '1 second' WHERE id = $1`, id)
}

func TestTaskRunsOnceFromCreationToReport(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	created := s.create(func(task *New) {
		task.ModelIdentifier, task.ReasoningEffort, task.ModelLabel, task.PromptVersion = "deep", "high", "Deep", "v1"
		task.Input = map[string]any{"question": "Why?"}
		task.Traceparent, task.Tracestate = "parent", "state"
	})
	want := Record{
		ID: created.ID, Type: "summary", OwnerID: "owner", Status: StatusQueued, ProfileID: "profile", Runtime: "api", ModelIdentifier: "deep", ReasoningEffort: "high",
		ModelLabel: "Deep", PromptVersion: "v1", Input: json.RawMessage(`{"question": "Why?"}`), RunWithin: time.Minute, ExpiresAt: created.CreatedAt.Add(time.Minute),
		Traceparent: "parent", Tracestate: "state", CreatedAt: created.CreatedAt,
	}
	requireRecord(t, created, want)
	if ok, err := s.Answer(ctx, created.ID, "early"); err != nil || ok {
		t.Fatal("answered before a claim", err)
	}
	if _, err := s.Finish(ctx, created.ID, "api", Report{}); !errors.Is(err, ErrNotFound) {
		t.Fatal("finished before a claim", err)
	}
	claimed := s.claim(summaries, created.ID)
	want.Status, want.ClaimedAt = StatusRunning, claimed.ClaimedAt
	want.ExpiresAt = claimed.ClaimedAt.Add(time.Minute)
	requireRecord(t, claimed, want)
	s.claim(summaries, "")

	s.answer(created.ID, "because", true)
	s.answer(created.ID, "because", true)
	s.answer(created.ID, "changed", false)
	want.Answer, want.Status = json.RawMessage(`"because"`), StatusSucceeded
	want.ModelLabel = "deep-2"
	for range 2 { // a worker repeats a report whose response it lost
		done, err := s.Finish(ctx, created.ID, "api", Report{Model: "deep-2", Usage: agents.Usage{Requests: 3}, Metadata: map[string]any{"runtime": "api"}})
		if err != nil {
			t.Fatal(err)
		}
		want.FinishedAt = done.FinishedAt
		requireRecord(t, done, want)
	}
	var requests int
	if err := s.pool.QueryRow(ctx, `SELECT (usage->>'requests')::int FROM agent_tasks WHERE metadata->>'runtime' = 'api' AND finished_at IS NOT NULL`).Scan(&requests); err != nil || requests != 3 {
		t.Fatal(requests, err)
	}
}

func requireRecord(t *testing.T, got, want Record) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("task\n%+v, want\n%+v", got, want)
	}
}

// answer submits an answer and requires it to be stored or refused.
func (s *testStore) answer(id, answer string, stored bool) {
	s.t.Helper()
	if ok, err := s.Answer(context.Background(), id, answer); err != nil || ok != stored {
		s.t.Fatalf("answer %q stored: %t, %v", answer, ok, err)
	}
}

// A task is created in the transaction of its creator's own record, so both exist or neither.
func TestTaskFollowsItsCreatorsTransaction(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const id = "00000000-0000-4000-8000-000000000001"
	if _, err = NewStore(tx).Create(ctx, New{ID: id, Type: "summary", OwnerID: "owner", ProfileID: "profile", Runtime: "api", StartWithin: time.Minute, RunWithin: time.Minute}); err != nil {
		t.Fatal(err)
	}
	s.claim(summaries, "")
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatal("task outlived its transaction", err)
	}
	if _, err = s.Create(ctx, New{ID: id, Type: "summary", Input: make(chan int)}); err == nil {
		t.Fatal("stored an input that has no JSON form")
	}
}

func TestCreationWakesWaitingWorkers(t *testing.T) {
	s := newTestStore(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	connection, err := s.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	if _, err = connection.Exec(ctx, "LISTEN "+ReadyChannel); err != nil {
		t.Fatal(err)
	}
	// Tests of other packages share the database's channels, so their tasks may come first.
	const taskType = "wakes waiting workers"
	s.create(func(task *New) { task.Type = taskType })
	for payload := ""; payload != taskType; {
		notification, err := connection.Conn().WaitForNotification(ctx)
		if err != nil {
			t.Fatal(err)
		}
		payload = notification.Payload
	}
}

func TestClaimOrderAndWhatAWorkerCanRun(t *testing.T) {
	s := newTestStore(t)
	older := s.create(nil)
	newer := s.create(nil)
	urgent := s.create(func(task *New) { task.Priority = 10 })
	otherType := s.create(func(task *New) { task.Type, task.Priority = "translation", 20 })
	otherProfile := s.create(func(task *New) { task.ProfileID, task.Priority = "elsewhere", 20 })
	for _, id := range []string{urgent.ID, older.ID, newer.ID, ""} {
		s.claim(summaries, id)
	}
	s.claim(Worker{ID: "worker", Runtime: "api", Types: []string{"summary", "translation"}, ProfileIDs: []string{"profile"}}, otherType.ID)
	s.claim(Worker{ID: "worker", Runtime: "api", Types: []string{"summary"}, ProfileIDs: []string{"profile", "elsewhere"}}, otherProfile.ID)
}

// The profile names that a worker sends are its own claim; its runtime comes from its secret.
func TestAWorkerReachesOnlyTasksOfItsRuntime(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	api := s.create(nil)
	s.claim(cliSummaries, "")
	s.claim(Worker{ID: "worker", Types: summaries.Types, ProfileIDs: summaries.ProfileIDs}, "")
	s.claim(summaries, api.ID)
	if _, err := s.Finish(ctx, api.ID, "cli", Report{Category: "cli"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a CLI worker closed an API task: %v", err)
	}
	s.require(api.ID, StatusRunning, "")
	cli := s.create(func(task *New) { task.Runtime = "cli" })
	s.claim(summaries, "")
	s.claim(cliSummaries, cli.ID)
}

func TestParallelClaimsNeverShareATask(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	const waiting = 12
	for range waiting {
		s.create(nil)
	}
	// Each worker claims once per task, so together they ask more often than there is work.
	claims := make(chan Record, 4*waiting)
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			for range waiting {
				if record, err := s.Claim(ctx, summaries); err == nil {
					claims <- record
				} else if !errors.Is(err, ErrNone) {
					t.Error(err)
				}
			}
		})
	}
	group.Wait()
	close(claims)
	claimed := map[string]int{}
	for record := range claims {
		claimed[record.ID]++
	}
	for id, times := range claimed {
		if times != 1 {
			t.Errorf("%s claimed %d times", id, times)
		}
	}
	if len(claimed) != waiting {
		t.Fatalf("%d of %d tasks claimed", len(claimed), waiting)
	}
}

func TestTimeClosesTasks(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	waited := s.create(nil)
	s.passTime(waited.ID)
	s.claim(summaries, "")
	s.require(waited.ID, StatusFailed, CategoryQueueTimeout)

	slow := s.create(nil)
	s.claim(summaries, slow.ID)
	s.passTime(slow.ID)
	s.answer(slow.ID, "late", false)
	s.claim(summaries, "") // a run that never reports is not started again
	s.require(slow.ID, StatusFailed, CategoryTimeout)

	// A worker's report on a run that took too long cannot hide that.
	late := s.create(nil)
	s.claim(summaries, late.ID)
	s.passTime(late.ID)
	if done, err := s.Finish(ctx, late.ID, "api", Report{Category: "cli"}); err != nil || done.Status != StatusFailed || done.ErrorCategory != CategoryTimeout {
		t.Fatalf("%+v %v", done, err)
	}
}

func TestFinishWithinEndsALateStart(t *testing.T) {
	s := newTestStore(t)
	created := s.create(func(task *New) { task.RunWithin, task.FinishWithin = time.Hour, 90*time.Second })
	if claimed := s.claim(summaries, created.ID); !claimed.ExpiresAt.Equal(created.CreatedAt.Add(90 * time.Second)) {
		t.Fatalf("run ends at %s, created at %s", claimed.ExpiresAt, created.CreatedAt)
	}
}

func TestRunWithoutAnAnswerFails(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	for category, want := range map[string]string{"": CategoryNoSubmission, "provider": "provider"} {
		task := s.create(nil)
		s.claim(summaries, task.ID)
		if done, err := s.Finish(ctx, task.ID, "api", Report{Category: category}); err != nil || done.Status != StatusFailed || done.ErrorCategory != want {
			t.Fatalf("%q: %+v %v", category, done, err)
		}
		s.answer(task.ID, "late", false)
	}
	// An answer that was accepted stays accepted when the run then breaks.
	answered := s.create(nil)
	s.claim(summaries, answered.ID)
	s.answer(answered.ID, "good", true)
	if done, err := s.Finish(ctx, answered.ID, "api", Report{Category: "cli"}); err != nil || done.Status != StatusSucceeded || done.ErrorCategory != "" {
		t.Fatalf("%+v %v", done, err)
	}
}

func TestInvalidAnswersCloseATaskAtTheLimit(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	task := s.create(nil)
	s.claim(summaries, task.ID)
	for _, want := range []struct {
		closed           bool
		status, category string
	}{{false, StatusRunning, ""}, {true, StatusFailed, "invalid_output"}, {false, StatusFailed, "invalid_output"}} {
		if closed, err := s.Reject(ctx, task.ID, 2, "invalid_output"); err != nil || closed != want.closed {
			t.Fatalf("closed %t, want %t: %v", closed, want.closed, err)
		}
		s.require(task.ID, want.status, want.category)
	}
}

func TestACreatorClosesTheTasksItNoLongerNeeds(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	running, answered, queued, other := s.create(nil), s.create(nil), s.create(nil), s.create(nil)
	s.claim(summaries, running.ID)
	s.claim(summaries, answered.ID)
	s.answer(answered.ID, "good", true)
	if err := s.Close(ctx, "not_needed", running.ID, answered.ID, queued.ID); err != nil {
		t.Fatal(err)
	}
	s.require(running.ID, StatusFailed, "not_needed")
	s.require(answered.ID, StatusSucceeded, "")
	s.require(queued.ID, StatusFailed, "not_needed")
	s.answer(running.ID, "late", false)
	s.claim(summaries, other.ID)
	s.claim(summaries, "")
	if err := s.Close(ctx, "not_needed"); err != nil {
		t.Errorf("closing nothing: %v", err)
	}
	s.require(other.ID, StatusRunning, "")
}

func TestARunRecordsItsFirstContextReadAndItsReport(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	times := func(id string) (served, finished, reported *time.Time) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, `SELECT context_served_at, finished_at, reported_at FROM agent_tasks WHERE id = $1`, id).Scan(&served, &finished, &reported); err != nil {
			t.Fatal(err)
		}
		return served, finished, reported
	}
	serve := func(id string) {
		t.Helper()
		if err := s.ContextServed(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	task := s.create(nil)
	serve("not an ID")
	serve(task.ID)
	if served, _, _ := times(task.ID); served != nil {
		t.Error("a task that no worker has claimed was read")
	}
	s.claim(summaries, task.ID)
	serve(task.ID)
	first, _, _ := times(task.ID)
	serve(task.ID)
	s.answer(task.ID, "good", true)
	if served, finished, reported := times(task.ID); first == nil || !served.Equal(*first) || finished == nil || reported != nil {
		t.Errorf("answered: read %v then %v, finished %v, reported %v", first, served, finished, reported)
	}
	var before *time.Time
	for range 2 {
		if _, err := s.Finish(ctx, task.ID, "api", Report{}); err != nil {
			t.Fatal(err)
		}
		_, finished, reported := times(task.ID)
		if reported == nil || reported.Equal(*finished) || (before != nil && !reported.Equal(*before)) {
			t.Errorf("finished %v, reported %v then %v", finished, before, reported)
		}
		before = reported
	}
}

func TestOpenFindsOnlyWhatStillWaitsOrRuns(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	requireOpen := func(id string) {
		t.Helper()
		open, err := s.Open(ctx, "summary", "owner")
		if open.ID != id || (id == "") != errors.Is(err, ErrNotFound) {
			t.Fatalf("open task %q (%v), want %q", open.ID, err, id)
		}
	}
	requireOpen("")
	s.create(func(task *New) { task.OwnerID = "somebody else" })
	s.create(func(task *New) { task.Type = "translation" })
	requireOpen("")
	task := s.create(func(task *New) { task.Priority = 1 })
	requireOpen(task.ID)
	s.claim(summaries, task.ID)
	requireOpen(task.ID)
	s.passTime(task.ID)
	requireOpen("")
}

// A claim that began just before the task's time ran out may still be under way. Until it is
// done, the task must not look closed, or its owner could start a second one beside it.
func TestOpenWaitsForAClaimThatIsUnderWay(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	task := s.create(nil)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// The transaction's time stands still from its first statement, so its claim is in time.
	if _, err = tx.Exec(ctx, `SELECT now()`); err != nil {
		t.Fatal(err)
	}
	s.exec(`UPDATE agent_tasks SET expires_at = clock_timestamp() WHERE id = $1`, task.ID)
	if claimed, err := NewStore(tx).Claim(ctx, summaries); err != nil || claimed.ID != task.ID {
		t.Fatalf("claimed %+v: %v", claimed, err)
	}
	type result struct {
		task Record
		err  error
	}
	found := make(chan result, 1)
	go func() {
		open, err := s.Open(ctx, "summary", "owner")
		found <- result{open, err}
	}()
	select {
	case early := <-found:
		t.Fatalf("did not wait for the claim: %+v", early)
	case <-time.After(100 * time.Millisecond):
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if open := <-found; open.err != nil || open.task.ID != task.ID || open.task.Status != StatusRunning {
		t.Fatalf("open task %+v", open)
	}
}

func TestCLISlotsAreSharedAndHeldUntilTheReport(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	s.exec(`UPDATE runtime_policy SET cli_concurrency = 2`)
	cli := func(task *New) { task.Runtime = "cli" }
	first, second, third := s.create(cli), s.create(cli), s.create(cli)
	s.claim(cliSummaries, first.ID)
	s.claim(cliSummaries, second.ID)
	s.claim(cliSummaries, "")
	s.answer(first.ID, "good", true)
	s.claim(cliSummaries, "") // the CLI may still be running
	if _, err := s.Finish(ctx, first.ID, "cli", Report{}); err != nil {
		t.Fatal(err)
	}
	s.claim(cliSummaries, third.ID)
	// API tasks need no slot, and the slot of a lost run ends with its time.
	api := s.create(nil)
	s.claim(summaries, api.ID)
	fourth := s.create(cli)
	s.claim(cliSummaries, "")
	s.exec(`UPDATE agent_execution_leases SET expires_at = now() - interval '1 second' WHERE id = $1`, second.ID)
	s.claim(cliSummaries, fourth.ID)
}

func TestStopSwitchKeepsTasksFromRunning(t *testing.T) {
	s := newTestStore(t)
	before := s.create(nil)
	s.exec(`UPDATE runtime_policy SET ai_enabled = false`)
	s.claim(summaries, "")
	s.require(before.ID, StatusQueued, "")
	if refused := s.create(nil); refused.Status != StatusFailed || refused.ErrorCategory != "ai_disabled_or_budget" || refused.FinishedAt == nil {
		t.Fatalf("%+v", refused)
	}
	s.exec(`UPDATE runtime_policy SET ai_enabled = true`)
	s.claim(summaries, before.ID)
}

func TestRunLimitCountsTheRunsOfAGroup(t *testing.T) {
	s := newTestStore(t)
	limited := func(group string) func(*New) {
		return func(task *New) { task.RunGroup, task.RunLimit = group, 2 }
	}
	first, second, third := s.create(limited("battle")), s.create(limited("battle")), s.create(limited("battle"))
	other := s.create(limited("another battle"))
	s.claim(summaries, first.ID)
	s.claim(summaries, second.ID)
	s.claim(summaries, "") // closes the third task, which got no run
	if refused := s.require(third.ID, StatusFailed, "run_limit"); refused.ClaimedAt != nil || refused.FinishedAt == nil {
		t.Fatalf("%+v", refused)
	}
	if late := s.create(limited("battle")); late.Status != StatusFailed || late.ErrorCategory != "ai_disabled_or_budget" {
		t.Fatalf("%+v", late)
	}
	s.claim(summaries, other.ID)
}

func TestUnknownTasks(t *testing.T) {
	s, ctx := newTestStore(t), context.Background()
	for _, id := range []string{"not-an-id", "00000000-0000-4000-8000-000000000099"} {
		if _, err := s.Get(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q): %v", id, err)
		}
		if _, err := s.Finish(ctx, id, "api", Report{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("Finish(%q): %v", id, err)
		}
		if ok, err := s.Answer(ctx, id, "answer"); ok || err != nil {
			t.Errorf("Answer(%q): %t, %v", id, ok, err)
		}
		if _, err := s.Reject(ctx, id, 1, "invalid"); err != nil {
			t.Errorf("Reject(%q): %v", id, err)
		}
	}
}
