// Exercises engine probe responses as the worker and database enter and leave readiness.

package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/worker"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/httpapi"
)

func TestEngineProbesFollowWorkerAndDatabaseLifecycle(t *testing.T) {
	repository := &idleHealthRepository{claiming: make(chan struct{}, 1), answer: make(chan struct{})}
	engineWorker, err := worker.New(repository, nil, worker.Config{
		WorkerID: "health-test", PollInterval: time.Millisecond, LeaseDuration: time.Second,
		HeartbeatInterval: 100 * time.Millisecond, ShutdownTimeout: time.Second, MaxAttempts: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := httpapi.NewLifecycleHandler(nil)
	check := func(path string, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		lifecycle.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != want {
			t.Fatalf("%s = %d, want %d", path, response.Code, want)
		}
	}
	check("/livez", http.StatusOK)
	check("/startupz", http.StatusServiceUnavailable)
	database := &healthDatabase{}
	lifecycle.Activate(http.NotFoundHandler(), database, engineWorker.Ready)
	check("/startupz", http.StatusOK)
	check("/readyz", http.StatusServiceUnavailable)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan struct{})
	go func() { defer close(finished); engineWorker.Run(ctx) }()
	select {
	case <-repository.claiming:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}
	check("/readyz", http.StatusServiceUnavailable)
	close(repository.answer)
	for deadline := time.Now().Add(time.Second); !engineWorker.Ready(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("worker was not ready after an answered claim")
		}
	}
	check("/readyz", http.StatusOK)
	database.err = errors.New("database unavailable")
	check("/readyz", http.StatusServiceUnavailable)
	check("/livez", http.StatusOK)
	database.err = nil
	check("/readyz", http.StatusOK)
	cancel()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
	check("/readyz", http.StatusServiceUnavailable)
	check("/livez", http.StatusOK)
}

// idleHealthRepository has an empty queue and holds back its answers until answer is closed.
type idleHealthRepository struct {
	worker.Repository
	claiming chan struct{}
	answer   chan struct{}
}

func (r *idleHealthRepository) ClaimBattle(ctx context.Context, _ string, _ time.Duration, _ int) (*queue.Job, error) {
	select {
	case r.claiming <- struct{}{}:
	default:
	}
	select {
	case <-r.answer:
		return nil, queue.ErrNoBattleAvailable
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

type healthDatabase struct{ err error }

func (d *healthDatabase) Ping(context.Context) error { return d.err }

func (r *idleHealthRepository) ExpireBattles(context.Context) error             { return nil }
func (r *idleHealthRepository) FailExhaustedBattles(context.Context, int) error { return nil }
