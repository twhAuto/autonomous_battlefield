// Checks that a battle whose statement PostgreSQL cancelled goes back to the queue with its
// attempt refunded, and that the worker keeps running.

package worker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/metrics"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
)

var errStatementCancelled = fmt.Errorf("save battle: %w", &pgconn.PgError{Code: "57014"})

// requeueRepository answers each requeue with the next of its errors, then succeeds.
type requeueRepository struct {
	*fakeBattleRepository
	requeueErrs []error
	requeues    int
	onRequeue   func(context.Context)
}

func (r *requeueRepository) RequeueBattle(ctx context.Context, lease queue.Lease) error {
	r.requeues++
	if r.onRequeue != nil {
		r.onRequeue(ctx)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(r.requeueErrs) == 0 {
		return r.fakeBattleRepository.RequeueBattle(ctx, lease)
	}
	err := r.requeueErrs[0]
	r.requeueErrs = r.requeueErrs[1:]
	return err
}

func TestCancelledStatementRequeuesTheBattle(t *testing.T) {
	invalid := testJob(1)
	invalid.Scenario = game.Scenario{}
	for name, test := range map[string]struct {
		job        *queue.Job
		repository *fakeBattleRepository
	}{
		"saving a tick":       {testJob(100), &fakeBattleRepository{saveErr: errStatementCancelled}},
		"completing":          {testJob(1), &fakeBattleRepository{completeErr: errStatementCancelled}},
		"failing the battle":  {invalid, &fakeBattleRepository{failErr: errStatementCancelled}},
		"extending the lease": {testJob(100), &fakeBattleRepository{pausedChecks: 2, heartbeatErr: errStatementCancelled}},
	} {
		t.Run(name, func(t *testing.T) { checkCancelledStatementRequeues(t, test.job, test.repository) })
	}
}

// checkCancelledStatementRequeues cancels the first two requeues too, because the lock that held
// up the statement can hold them up as well.
func checkCancelledStatementRequeues(t *testing.T, job *queue.Job, battles *fakeBattleRepository) {
	t.Helper()
	repository := &requeueRepository{fakeBattleRepository: battles, requeueErrs: []error{errStatementCancelled, errStatementCancelled}}
	var logs bytes.Buffer
	worker, err := NewWithLogger(repository, nil, testWorkerConfig(), slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	worker.ready.Store(true)
	before := processedOutcomes(t)
	worker.processClaimedBattle(context.Background(), job, 1)
	if !repository.requeued || repository.requeues != 3 {
		t.Fatalf("requeued = %v after %d tries, want success at the third", repository.requeued, repository.requeues)
	}
	if !worker.Ready() {
		t.Error("the worker is not ready after returning one battle")
	}
	if got := processedOutcomes(t)[metrics.BattleError] - before[metrics.BattleError]; got != 1 {
		t.Errorf("recorded %v failed attempts, want 1", got)
	}
	for _, event := range []string{"battle_requeued_after_limit", "battle_processing_stopped"} {
		if strings.Count(logs.String(), event) != 1 {
			t.Errorf("want one %s in %s", event, logs.String())
		}
	}
}

func TestCancelledStatementStopsRequeueing(t *testing.T) {
	for name, want := range map[string]error{"battle ended": queue.ErrLeaseLost, "database is away": errWorkerRepository} {
		t.Run(name, func(t *testing.T) {
			// A third requeue would succeed, so one try too many shows.
			repository := &requeueRepository{
				fakeBattleRepository: &fakeBattleRepository{saveErr: errStatementCancelled},
				requeueErrs:          []error{errStatementCancelled, want},
			}
			worker, err := New(repository, nil, testWorkerConfig())
			if err != nil {
				t.Fatal(err)
			}
			if err := worker.process(context.Background(), testJob(100)); !errors.Is(err, want) {
				t.Fatalf("process() error = %v, want %v", err, want)
			}
			if repository.requeued || repository.requeues != 2 {
				t.Fatalf("requeued = %v after %d tries, want none after the second", repository.requeued, repository.requeues)
			}
		})
	}
}

// The engine stops while a requeue waits for a lock or for a connection that is stuck.
func TestStoppingEngineInterruptsARequeue(t *testing.T) {
	config := testWorkerConfig()
	config.LeaseDuration = 10 * time.Second
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repository := &requeueRepository{fakeBattleRepository: &fakeBattleRepository{saveErr: errStatementCancelled}}
	repository.onRequeue = func(requeueCtx context.Context) { cancel(); <-requeueCtx.Done() }
	worker, err := New(repository, nil, config)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	err = worker.process(ctx, testJob(100))
	// A plain cancellation would count as a graceful handoff and stay out of the log.
	if !errors.Is(err, errStatementCancelled) || errors.Is(err, context.Canceled) {
		t.Fatalf("process() error = %v, want only the cancelled statement", err)
	}
	if elapsed := time.Since(started); repository.requeued || repository.requeues != 1 || elapsed > config.LeaseDuration/2 {
		t.Fatalf("requeued = %v after %d tries in %s, want one interrupted try", repository.requeued, repository.requeues, elapsed)
	}
}

// A lock that is never released must not hold the slot for good.
func TestCancelledStatementStopsRequeueingWithTheLease(t *testing.T) {
	config := testWorkerConfig()
	config.LeaseDuration, config.HeartbeatInterval = 50*time.Millisecond, 10*time.Millisecond
	repository := &requeueRepository{fakeBattleRepository: &fakeBattleRepository{saveErr: errStatementCancelled}}
	repository.onRequeue = func(context.Context) {
		repository.requeueErrs = []error{errStatementCancelled}
		time.Sleep(time.Millisecond)
	}
	worker, err := New(repository, nil, config)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := worker.process(t.Context(), testJob(100)); !errors.Is(err, errStatementCancelled) {
		t.Fatalf("process() error = %v, want the cancelled statement", err)
	}
	if elapsed := time.Since(started); repository.requeues < 2 || elapsed < config.LeaseDuration || elapsed > 5*time.Second {
		t.Fatalf("gave up after %d tries in %s, want several tries for %s", repository.requeues, elapsed, config.LeaseDuration)
	}
}

// The handoff of a stopping engine can take half of its shutdown time. It gets one.
func TestStoppingEngineHandsABattleBackOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repository := &requeueRepository{fakeBattleRepository: &fakeBattleRepository{}, requeueErrs: []error{errStatementCancelled}}
	worker, err := New(repository, nil, testWorkerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.process(ctx, testJob(100)); !errors.Is(err, errStatementCancelled) {
		t.Fatalf("process() error = %v, want the cancelled statement", err)
	}
	if repository.requeued || repository.requeues != 1 {
		t.Fatalf("requeued = %v after %d tries, want one try", repository.requeued, repository.requeues)
	}
}

func TestOtherFailuresLeaveTheBattleToItsLease(t *testing.T) {
	repository := &requeueRepository{fakeBattleRepository: &fakeBattleRepository{saveErr: errWorkerRepository}}
	worker, err := New(repository, nil, testWorkerConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.process(context.Background(), testJob(100)); !errors.Is(err, errWorkerRepository) {
		t.Fatalf("process() error = %v, want the repository error", err)
	}
	if repository.requeues != 0 {
		t.Fatal("a battle was requeued after an error that is not a cancelled statement")
	}
}
