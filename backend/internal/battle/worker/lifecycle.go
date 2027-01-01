// Manages readiness, pause waits, lease heartbeats, and cancellation handoff so
// interrupted battle work can be requeued.

package worker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/metrics"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/sqlstate"
)

func (w *Worker) Ready() bool { return w.ready.Load() && !w.shuttingDown.Load() }

func pausedTickResult(err error) (string, bool, error) {
	if errors.Is(err, context.Canceled) {
		return "", false, nil
	}
	return metrics.BattleError, true, err
}

func requeueOutcome(err error) (string, error) {
	if errors.Is(err, context.Canceled) {
		return metrics.BattleRequeued, err
	}
	return metrics.BattleError, err
}

// lostLeaseOutcome tells a battle that somebody stopped, which is no error, from one whose
// lease was lost, which the processing-failure alert counts. It stays a lost lease when the
// battle cannot be read.
func (w *Worker) lostLeaseOutcome(ctx context.Context, lease queue.Lease, leaseLost error) (string, error) {
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.config.ShutdownTimeout)
	defer cancel()
	stopped, err := w.repository.BattleStopped(readCtx, lease)
	if !stopped {
		return metrics.BattleLeaseLost, errors.Join(leaseLost, err)
	}
	w.logger.InfoContext(ctx, "battle_attempt_stopped", "battle_id", lease.BattleID, "attempt", lease.Attempt)
	return metrics.BattleStopped, nil
}

func (w *Worker) persistTickAndRequeue(ctx context.Context, lease queue.Lease, transition game.Transition) error {
	w.shuttingDown.Store(true)
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.config.ShutdownTimeout)
	defer cancel()
	if err := w.repository.SaveTick(shutdownCtx, lease, transition, w.config.LeaseDuration); err != nil {
		return err
	}
	if err := w.repository.RequeueBattle(shutdownCtx, lease); err != nil {
		if errors.Is(err, queue.ErrLeaseLost) {
			return err
		}
		return fmt.Errorf("requeue during shutdown: %w", err)
	}
	w.logger.InfoContext(shutdownCtx, "battle_requeued_for_shutdown",
		"battle_id", lease.BattleID,
		"attempt", lease.Attempt,
		"persisted_tick", transition.Tick,
	)
	return context.Canceled
}

func (w *Worker) waitUntilNextTick(ctx context.Context, lease queue.Lease, deadline time.Time) error {
	for {
		pausedFor, err := w.waitWhilePaused(ctx, lease)
		if err != nil {
			return err
		}
		deadline = deadline.Add(pausedFor)
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil
		}
		waitFor := min(remaining, w.config.HeartbeatInterval)
		if !wait(ctx, waitFor) {
			return context.Canceled
		}
		if time.Now().Before(deadline) {
			if err := w.repository.HeartbeatBattle(ctx, lease, w.config.LeaseDuration); err != nil {
				return err
			}
		}
	}
}

// waitWhilePaused retains and heartbeats the current lease so resuming
// continues the same simulation instead of rebuilding it from tick zero.
func (w *Worker) waitWhilePaused(ctx context.Context, lease queue.Lease) (time.Duration, error) {
	paused, err := w.repository.BattlePaused(ctx, lease)
	if err != nil || !paused {
		return 0, err
	}
	started := time.Now()
	w.logger.InfoContext(ctx, "battle_paused", "battle_id", lease.BattleID, "attempt", lease.Attempt)
	nextHeartbeat := time.Now()
	for paused {
		if !wait(ctx, min(100*time.Millisecond, w.config.HeartbeatInterval)) {
			return time.Since(started), context.Canceled
		}
		if !time.Now().Before(nextHeartbeat) {
			if err := w.repository.HeartbeatBattle(ctx, lease, w.config.LeaseDuration); err != nil {
				return time.Since(started), err
			}
			nextHeartbeat = time.Now().Add(w.config.HeartbeatInterval)
		}
		paused, err = w.repository.BattlePaused(ctx, lease)
		if err != nil {
			return time.Since(started), err
		}
	}
	w.logger.InfoContext(ctx, "battle_resumed", "battle_id", lease.BattleID, "attempt", lease.Attempt, "paused_ms", time.Since(started).Milliseconds())
	return time.Since(started), nil
}

func (w *Worker) requeueAfterCancellation(ctx context.Context, lease queue.Lease) error {
	w.shuttingDown.Store(true)
	requeueCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), w.config.ShutdownTimeout)
	defer cancel()
	if err := w.repository.RequeueBattle(requeueCtx, lease); err != nil {
		if errors.Is(err, queue.ErrLeaseLost) {
			return err
		}
		return fmt.Errorf("requeue during shutdown: %w", err)
	}
	w.logger.InfoContext(requeueCtx, "battle_requeued_for_shutdown",
		"battle_id", lease.BattleID,
		"attempt", lease.Attempt,
	)
	return context.Canceled
}

// returnCancelledBattle requeues a battle that stopped because PostgreSQL cancelled one of its
// statements, as a stopping engine does, so that the attempt is refunded. The requeue can wait
// for the same lock and be cancelled too. It is then tried again for the length of a lease.
// After that, or as soon as the engine stops, the slot gives up and the lease expires as after
// a crash: a stopping engine has no time for more than the one handoff it makes itself.
func (w *Worker) returnCancelledBattle(ctx context.Context, lease queue.Lease, processErr error) error {
	if !sqlstate.StatementCancelled(processErr) {
		return processErr
	}
	requeueCtx, cancel := context.WithTimeout(ctx, w.config.LeaseDuration)
	defer cancel()
	for requeueCtx.Err() == nil {
		err := w.repository.RequeueBattle(requeueCtx, lease)
		if err == nil {
			w.logger.WarnContext(ctx, "battle_requeued_after_limit", "battle_id", lease.BattleID, "attempt", lease.Attempt)
			return processErr
		}
		if requeueCtx.Err() == nil && !sqlstate.StatementCancelled(err) {
			return errors.Join(processErr, fmt.Errorf("requeue after a cancelled statement: %w", err))
		}
	}
	return processErr
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
