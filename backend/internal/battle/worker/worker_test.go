// Exercises claimed battle execution, pause and heartbeat handling, shutdown requeue,
// failure paths, and decision windows.

package worker

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/briefing"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/metrics"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	battle "github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
)

func TestWorkerCompletesClaimedBattle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repo := &fakeBattleRepository{job: testJob(1)}
	repo.onComplete = cancel
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	worker, err := NewWithLogger(repo, nil, testWorkerConfig(), logger)
	if err != nil {
		t.Fatalf("New() returned an error: %v", err)
	}

	worker.Run(ctx)
	if repo.completed == nil || repo.completed.Result == nil {
		t.Fatalf("completed transition = %#v, want a result", repo.completed)
	}
	if repo.claims != 1 {
		t.Fatalf("claims = %d, want 1", repo.claims)
	}
	for _, message := range []string{"battle_worker_ready", "battle_claimed", "battle_completed", "battle_worker_stopped"} {
		if !strings.Contains(logs.String(), `"msg":"`+message+`"`) {
			t.Fatalf("logs do not contain %q: %s", message, logs.String())
		}
	}
}

// BattlefieldEngineProcessingFailure alerts on lease_lost, so a battle whose lease is lost
// while saving a tick must be recorded as lease_lost, not as a generic error, and a battle that
// somebody stopped must not be recorded as either.
func TestLostLeaseAndStoppedBattleHaveTheirOwnOutcomes(t *testing.T) {
	for name, test := range map[string]struct {
		repository  fakeBattleRepository
		wantOutcome string
		wantLog     string
	}{
		"reclaimed":   {wantOutcome: metrics.BattleLeaseLost, wantLog: `"level":"WARN","msg":"battle_lease_lost"`},
		"unreadable":  {repository: fakeBattleRepository{stopped: true, stoppedErr: errWorkerRepository}, wantOutcome: metrics.BattleLeaseLost, wantLog: `"level":"WARN","msg":"battle_lease_lost"`},
		"was stopped": {repository: fakeBattleRepository{stopped: true}, wantOutcome: metrics.BattleStopped, wantLog: `"level":"INFO","msg":"battle_attempt_stopped"`},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			test.repository.saveErr = queue.ErrLeaseLost
			worker, err := NewWithLogger(&test.repository, nil, testWorkerConfig(), slog.New(slog.NewJSONHandler(&logs, nil)))
			if err != nil {
				t.Fatal(err)
			}
			want := processedOutcomes(t)
			want[test.wantOutcome]++
			worker.processClaimedBattle(context.Background(), testJob(100), 1)
			if got := processedOutcomes(t); !maps.Equal(got, want) {
				t.Errorf("outcomes = %v, want %v", got, want)
			}
			if !strings.Contains(logs.String(), test.wantLog) || strings.Contains(logs.String(), "battle_processing_stopped") {
				t.Errorf("logs = %s, want %s", logs.String(), test.wantLog)
			}
		})
	}
}

// Shutdown cancels the context: a cancelled pause wait keeps the battle running until
// the tick boundary requeues it, and a cancelled requeue records requeued. Any other
// failure ends the attempt as error, which the processing-failure alert counts.
func TestCancellationAndFailureOutcomes(t *testing.T) {
	failure := errors.New("database unavailable")
	if outcome, finished, err := pausedTickResult(context.Canceled); outcome != "" || finished || err != nil {
		t.Errorf("cancelled pause = %q, %v, %v; want the battle to continue", outcome, finished, err)
	}
	if outcome, finished, err := pausedTickResult(failure); outcome != metrics.BattleError || !finished || !errors.Is(err, failure) {
		t.Errorf("failed pause = %q, %v, %v; want error, finished", outcome, finished, err)
	}
	if outcome, err := requeueOutcome(context.Canceled); outcome != metrics.BattleRequeued || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled requeue = %q, %v; want requeued", outcome, err)
	}
	if outcome, err := requeueOutcome(failure); outcome != metrics.BattleError || !errors.Is(err, failure) {
		t.Errorf("failed requeue = %q, %v; want error", outcome, err)
	}
}

// processedOutcomes reads battlefield_engine_battles_processed_total by outcome.
func processedOutcomes(t *testing.T) map[string]float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]float64{}
	for _, family := range families {
		if family.GetName() != "battlefield_engine_battles_processed_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "outcome" {
					counts[label.GetValue()] = metric.GetCounter().GetValue()
				}
			}
		}
	}
	return counts
}

func TestWorkerRequeuesAtTickBoundaryOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repo := &fakeBattleRepository{job: testJob(100)}
	repo.onSave = cancel
	worker, err := New(repo, nil, testWorkerConfig())
	if err != nil {
		t.Fatalf("New() returned an error: %v", err)
	}

	worker.Run(ctx)
	if !repo.requeued {
		t.Fatal("battle was not requeued during shutdown")
	}
}

func TestNewWorkerRejectsInvalidConfiguration(t *testing.T) {
	valid := testWorkerConfig()
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{name: "worker ID", mutate: func(config *Config) { config.WorkerID = "" }},
		{name: "poll interval", mutate: func(config *Config) { config.PollInterval = 0 }},
		{name: "lease duration", mutate: func(config *Config) { config.LeaseDuration = 0 }},
		{name: "heartbeat interval", mutate: func(config *Config) { config.HeartbeatInterval = 0 }},
		{name: "heartbeat at lease duration", mutate: func(config *Config) { config.HeartbeatInterval = config.LeaseDuration }},
		{name: "shutdown timeout", mutate: func(config *Config) { config.ShutdownTimeout = 0 }},
		{name: "max attempts", mutate: func(config *Config) { config.MaxAttempts = 0 }},
		{name: "concurrency", mutate: func(config *Config) { config.Concurrency = -1 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			configuration := valid
			test.mutate(&configuration)
			if _, err := NewWithLogger(&fakeBattleRepository{}, nil, configuration, nil); err == nil {
				t.Fatal("NewWithLogger() accepted invalid configuration")
			}
		})
	}

	if _, err := NewWithLogger(&fakeBattleRepository{}, nil, valid, nil); err != nil {
		t.Fatalf("NewWithLogger() rejected a nil logger: %v", err)
	}
}

func TestWorkerWaitsWhilePausedAndHeartbeatsLease(t *testing.T) {
	repository := &fakeBattleRepository{pausedChecks: 2}
	config := testWorkerConfig()
	config.HeartbeatInterval = time.Millisecond
	config.LeaseDuration = 10 * time.Millisecond
	worker, err := New(repository, nil, config)
	if err != nil {
		t.Fatal(err)
	}
	pausedFor, err := worker.waitWhilePaused(context.Background(), queue.Lease{BattleID: "battle-1", Attempt: 1, Owner: "worker-1"})
	if err != nil || pausedFor <= 0 || repository.heartbeats == 0 {
		t.Fatalf("pausedFor=%v heartbeats=%d err=%v", pausedFor, repository.heartbeats, err)
	}
}

func TestWorkerRunStopsWhenAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	worker, _ := New(&fakeBattleRepository{}, nil, testWorkerConfig())
	worker.Run(ctx)
	if worker.Ready() {
		t.Fatal("worker remained ready after cancellation")
	}
}

// A database that is away must not end the engine: the worker stops being ready, keeps
// trying and plays the battle once the database answers again.
func TestWorkerRetriesFailedClaims(t *testing.T) {
	for _, step := range []string{"claim", "exhausted sweep"} {
		t.Run(step, func(t *testing.T) { checkRetriedClaims(t, step) })
	}
}

func checkRetriedClaims(t *testing.T, failingStep string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	repository := &interruptedRepository{fakeBattleRepository: &fakeBattleRepository{job: testJob(1)}, failing: failingStep, failures: 3}
	repository.onComplete = cancel
	var logs bytes.Buffer
	worker, err := NewWithLogger(repository, nil, testWorkerConfig(), slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	repository.ready = worker.Ready
	worker.Run(ctx)
	if repository.completed == nil {
		t.Fatal("the battle was not played after the database came back")
	}
	if got := strings.Count(logs.String(), `"msg":"battle_claim_failed"`); got != 3 {
		t.Fatalf("logged %d failed claims, want 3: %s", got, logs.String())
	}
	if before := repository.readyAtSweep[:4]; slices.Contains(before, true) {
		t.Fatalf("ready before the first successful claim: %v", before)
	}
	if !repository.readyAtCompletion {
		t.Fatal("the worker was not ready after a successful claim")
	}
}

func TestFailedClaimsWaitLongerUntilOneSucceeds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		started := time.Now()
		var claimedAt []time.Duration
		repository := claimFunc{&fakeBattleRepository{}, func() error {
			claimedAt = append(claimedAt, time.Since(started))
			switch len(claimedAt) {
			case 8:
				return queue.ErrNoBattleAvailable
			case 10:
				cancel()
			}
			return errWorkerRepository
		}}
		config := testWorkerConfig()
		config.PollInterval = time.Second
		worker, err := New(repository, nil, config)
		if err != nil {
			t.Fatal(err)
		}
		worker.Run(ctx)
		// Seven failures double the wait up to ten seconds. The eighth claim finds an empty
		// queue, so the next failure starts again from the poll interval.
		want := []time.Duration{0, 1, 3, 7, 15, 25, 35, 45, 46, 47}
		for index := range want {
			want[index] *= time.Second
		}
		if !slices.Equal(claimedAt, want) {
			t.Fatalf("claimed at %v, want %v", claimedAt, want)
		}
	})
}

// claimFunc answers every claim with the error of its function.
type claimFunc struct {
	*fakeBattleRepository
	claim func() error
}

func (r claimFunc) ClaimBattle(context.Context, string, time.Duration, int) (*queue.Job, error) {
	return nil, r.claim()
}

// interruptedRepository fails the named claim step a few times, as a restarting database
// does, and records the worker's readiness around it.
type interruptedRepository struct {
	*fakeBattleRepository
	failing           string
	failures          int
	ready             func() bool
	readyAtSweep      []bool
	readyAtCompletion bool
}

func (r *interruptedRepository) fail(step string) error {
	if r.failing != step || r.failures == 0 {
		return nil
	}
	r.failures--
	return errWorkerRepository
}

func (r *interruptedRepository) FailExhaustedBattles(context.Context, int) error {
	r.readyAtSweep = append(r.readyAtSweep, r.ready())
	return r.fail("exhausted sweep")
}

func (r *interruptedRepository) ClaimBattle(ctx context.Context, owner string, lease time.Duration, attempts int) (*queue.Job, error) {
	if err := r.fail("claim"); err != nil {
		return nil, err
	}
	return r.fakeBattleRepository.ClaimBattle(ctx, owner, lease, attempts)
}

func (r *interruptedRepository) CompleteBattle(ctx context.Context, lease queue.Lease, transition battle.Transition) error {
	r.readyAtCompletion = r.ready()
	return r.fakeBattleRepository.CompleteBattle(ctx, lease, transition)
}

func TestUndecodableSnapshotFailsOnlyItsBattle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repository := &fakeBattleRepository{job: &queue.Job{Lease: queue.Lease{BattleID: "bad", Attempt: 1, Owner: "worker-1"}, ScenarioError: errors.New("unexpected end of JSON input")}}
	worker, _ := New(cancelOnFailure{repository, cancel}, nil, testWorkerConfig())
	worker.Run(ctx)
	if repository.failedCode != "invalid_scenario" || repository.failedReason != "unexpected end of JSON input" {
		t.Fatalf("failure = %q %q, want invalid_scenario with the decode error", repository.failedCode, repository.failedReason)
	}
}

// cancelOnFailure ends the run once the worker fails a battle, so a test can tell that
// the claim loop outlived the failure.
type cancelOnFailure struct {
	*fakeBattleRepository
	cancel context.CancelFunc
}

func (r cancelOnFailure) FailBattle(ctx context.Context, lease queue.Lease, code, message string) error {
	defer r.cancel()
	return r.fakeBattleRepository.FailBattle(ctx, lease, code, message)
}

func TestWorkerProcessFailurePaths(t *testing.T) {
	t.Run("invalid scenario is marked failed", func(t *testing.T) {
		repository := &fakeBattleRepository{}
		worker, _ := New(repository, nil, testWorkerConfig())
		job := &queue.Job{Lease: queue.Lease{BattleID: "bad", Owner: "worker-1"}, Scenario: battle.Scenario{}}
		if err := worker.process(context.Background(), job); err != nil {
			t.Fatalf("process() returned an error: %v", err)
		}
		if repository.failedCode != "invalid_scenario" {
			t.Fatalf("failure code = %q, want invalid_scenario", repository.failedCode)
		}
	})

	t.Run("invalid scenario failure cannot be persisted", func(t *testing.T) {
		repository := &fakeBattleRepository{failErr: errWorkerRepository}
		worker, _ := New(repository, nil, testWorkerConfig())
		err := worker.process(context.Background(), &queue.Job{Lease: queue.Lease{BattleID: "bad"}})
		if !errors.Is(err, errWorkerRepository) {
			t.Fatalf("process() error = %v, want repository error", err)
		}
	})

	t.Run("save tick", func(t *testing.T) {
		repository := &fakeBattleRepository{saveErr: errWorkerRepository}
		worker, _ := New(repository, nil, testWorkerConfig())
		err := worker.process(context.Background(), testJob(100))
		if !errors.Is(err, errWorkerRepository) {
			t.Fatalf("process() error = %v, want repository error", err)
		}
	})

	t.Run("complete battle", func(t *testing.T) {
		repository := &fakeBattleRepository{completeErr: errWorkerRepository}
		worker, _ := New(repository, nil, testWorkerConfig())
		err := worker.process(context.Background(), testJob(1))
		if !errors.Is(err, errWorkerRepository) {
			t.Fatalf("process() error = %v, want repository error", err)
		}
	})
}

func TestWorkerShutdownHandoffs(t *testing.T) {
	lease := queue.Lease{BattleID: "battle-1", Attempt: 1, Owner: "worker-1"}
	transition := battle.Transition{Tick: 2}

	t.Run("persisted tick requeued", func(t *testing.T) {
		repository := &fakeBattleRepository{}
		worker, _ := New(repository, nil, testWorkerConfig())
		err := worker.persistTickAndRequeue(context.Background(), lease, transition)
		if !errors.Is(err, context.Canceled) || !repository.requeued || len(repository.saved) != 1 {
			t.Fatalf("persistTickAndRequeue() error = %v, repository = %#v", err, repository)
		}
	})

	for _, test := range []struct {
		name       string
		repository *fakeBattleRepository
		want       error
	}{
		{name: "save failure", repository: &fakeBattleRepository{saveErr: errWorkerRepository}, want: errWorkerRepository},
		{name: "requeue failure", repository: &fakeBattleRepository{requeueErr: errWorkerRepository}, want: errWorkerRepository},
		{name: "lease lost", repository: &fakeBattleRepository{requeueErr: queue.ErrLeaseLost}, want: queue.ErrLeaseLost},
	} {
		t.Run(test.name, func(t *testing.T) {
			worker, _ := New(test.repository, nil, testWorkerConfig())
			err := worker.persistTickAndRequeue(context.Background(), lease, transition)
			if !errors.Is(err, test.want) {
				t.Fatalf("persistTickAndRequeue() error = %v, want %v", err, test.want)
			}
		})
	}

	for _, test := range []struct {
		name       string
		repository *fakeBattleRepository
		want       error
	}{
		{name: "success", repository: &fakeBattleRepository{}, want: context.Canceled},
		{name: "failure", repository: &fakeBattleRepository{requeueErr: errWorkerRepository}, want: errWorkerRepository},
		{name: "lease lost", repository: &fakeBattleRepository{requeueErr: queue.ErrLeaseLost}, want: queue.ErrLeaseLost},
	} {
		t.Run("requeue "+test.name, func(t *testing.T) {
			worker, _ := New(test.repository, nil, testWorkerConfig())
			err := worker.requeueAfterCancellation(context.Background(), lease)
			if !errors.Is(err, test.want) {
				t.Fatalf("requeueAfterCancellation() error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestWorkerWaitsAndHeartbeats(t *testing.T) {
	t.Run("deadline", func(t *testing.T) {
		worker, _ := New(&fakeBattleRepository{}, nil, testWorkerConfig())
		if err := worker.waitUntilNextTick(context.Background(), queue.Lease{}, time.Now()); err != nil {
			t.Fatalf("waitUntilNextTick() returned an error: %v", err)
		}
	})

	t.Run("heartbeat", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		repository := &fakeBattleRepository{onHeartbeat: cancel}
		configuration := testWorkerConfig()
		configuration.HeartbeatInterval = time.Millisecond
		worker, _ := New(repository, nil, configuration)
		err := worker.waitUntilNextTick(ctx, queue.Lease{}, time.Now().Add(time.Minute))
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("waitUntilNextTick() error = %v, want cancellation after heartbeat", err)
		}
		if repository.heartbeats != 1 {
			t.Fatalf("heartbeats = %d, want 1", repository.heartbeats)
		}
	})

	t.Run("heartbeat failure", func(t *testing.T) {
		repository := &fakeBattleRepository{heartbeatErr: errWorkerRepository}
		configuration := testWorkerConfig()
		configuration.HeartbeatInterval = time.Millisecond
		worker, _ := New(repository, nil, configuration)
		err := worker.waitUntilNextTick(context.Background(), queue.Lease{}, time.Now().Add(time.Second))
		if !errors.Is(err, errWorkerRepository) {
			t.Fatalf("waitUntilNextTick() error = %v, want repository error", err)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		worker, _ := New(&fakeBattleRepository{}, nil, testWorkerConfig())
		if err := worker.waitUntilNextTick(ctx, queue.Lease{}, time.Now().Add(time.Second)); !errors.Is(err, context.Canceled) {
			t.Fatalf("waitUntilNextTick() error = %v, want context cancellation", err)
		}
		if wait(ctx, time.Second) {
			t.Fatal("wait() returned true for cancelled context")
		}
	})
}

type fakeBattleRepository struct {
	job          *queue.Job
	claims       int
	saved        []battle.Transition
	completed    *battle.Transition
	requeued     bool
	onSave       func()
	onComplete   func()
	onHeartbeat  func()
	claimErr     error
	saveErr      error
	completeErr  error
	heartbeatErr error
	requeueErr   error
	failErr      error
	failedCode   string
	failedReason string
	heartbeats   int
	pausedChecks int
	stopped      bool
	stoppedErr   error
}

var errWorkerRepository = errors.New("repository failure")

func (r *fakeBattleRepository) ClaimBattle(context.Context, string, time.Duration, int) (*queue.Job, error) {
	if r.claimErr != nil {
		return nil, r.claimErr
	}
	if r.job == nil || r.claims > 0 {
		return nil, queue.ErrNoBattleAvailable
	}
	r.claims++
	return r.job, nil
}

func (r *fakeBattleRepository) SaveTick(_ context.Context, _ queue.Lease, transition battle.Transition, _ time.Duration) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.saved = append(r.saved, transition)
	if r.onSave != nil {
		r.onSave()
		r.onSave = nil
	}
	return nil
}

func (r *fakeBattleRepository) CompleteBattle(_ context.Context, _ queue.Lease, transition battle.Transition) error {
	if r.completeErr != nil {
		return r.completeErr
	}
	r.completed = &transition
	if r.onComplete != nil {
		r.onComplete()
	}
	return nil
}

func (r *fakeBattleRepository) HeartbeatBattle(context.Context, queue.Lease, time.Duration) error {
	r.heartbeats++
	if r.onHeartbeat != nil {
		r.onHeartbeat()
		r.onHeartbeat = nil
	}
	return r.heartbeatErr
}

func (r *fakeBattleRepository) BattlePaused(context.Context, queue.Lease) (bool, error) {
	if r.pausedChecks > 0 {
		r.pausedChecks--
		return true, nil
	}
	return false, nil
}

func (r *fakeBattleRepository) BattleStopped(context.Context, string) (bool, error) {
	return r.stopped, r.stoppedErr
}

func (r *fakeBattleRepository) RequeueBattle(context.Context, queue.Lease) error {
	if r.requeueErr != nil {
		return r.requeueErr
	}
	r.requeued = true
	return nil
}

func (r *fakeBattleRepository) FailBattle(_ context.Context, _ queue.Lease, code, message string) error {
	r.failedCode, r.failedReason = code, message
	return r.failErr
}

func testWorkerConfig() Config {
	return Config{WorkerID: "worker-1", PollInterval: time.Millisecond, LeaseDuration: time.Second, HeartbeatInterval: 100 * time.Millisecond, ShutdownTimeout: time.Second, MaxAttempts: 3}
}

func testJob(maxTicks uint64) *queue.Job {
	plan := controller.PlanProposal{Name: "attack", ActionWeights: map[string]int64{battle.ActionAttack: 1500, battle.ActionDefend: 500}}
	blueprint := battle.Blueprint{Units: []battle.UnitSelection{{Type: "vanguard", Count: 1}}, RecruitmentPriority: []string{"vanguard"}}
	ruleset := battle.Ruleset{
		ID:           "castle-siege-v1",
		Version:      "1",
		DesignBudget: 120,
		StartingGold: 60,
		Units:        []battle.UnitType{{ID: "vanguard", Cost: 35, Health: 20, Attack: 10, Defense: 1, Speed: 2, Movement: 2, Range: 1, Vision: 2}},
		Upgrades:     []battle.Upgrade{{ID: "arsenal", Cost: 20, AttackBonus: 2}},
		Buildings: battle.BuildingRules{
			CastleHealth:        20,
			CastleDefense:       1,
			CastleVision:        4,
			CastleIncome:        10,
			EconomyCost:         50,
			EconomyHealth:       60,
			EconomyDefense:      2,
			EconomyVision:       2,
			EconomyIncome:       10,
			MaximumEconomyCount: 2,
		},
		Combat: battle.CombatRules{MinimumDamage: 1, DefendAttackPercent: 50, DefendDamageTakenPercent: 50, LootPercent: 50},
	}
	gameMap := battle.Map{
		Kind:   "authored",
		Width:  15,
		Height: 11,
		Rows: []string{
			"...............",
			".......#.......",
			"..b....#....b..",
			"...............",
			".......#.......",
			"...............",
			".......#.......",
			"...............",
			"..b....#....b..",
			".......#.......",
			"...............",
		},
		CastleSpawns: [2]battle.Position{{X: 1, Y: 5}, {X: 13, Y: 5}},
		EconomySites: [2][]battle.Position{{{X: 2, Y: 2}, {X: 2, Y: 8}}, {{X: 12, Y: 2}, {X: 12, Y: 8}}},
	}
	scenario := battle.Scenario{
		ID: "test", RulesVersion: "1", RulesetID: ruleset.ID, DecisionIntervalTicks: 10, Map: gameMap, Ruleset: ruleset,
		Factions: []battle.FactionSetup{
			{ID: "faction-a", Name: "A", Blueprint: blueprint, FallbackPlan: plan, ScriptedPlans: []controller.PlanProposal{plan}},
			{ID: "faction-b", Name: "B", Blueprint: blueprint, FallbackPlan: plan, ScriptedPlans: []controller.PlanProposal{plan}},
		},
	}
	return &queue.Job{Lease: queue.Lease{BattleID: "battle-1", Attempt: 1, Owner: "worker-1"}, Scenario: scenario, RequestedTicks: maxTicks}
}

type decisionBattleRepository struct {
	*fakeBattleRepository
	records            map[string]ai.DecisionRecord
	acceptModels       bool
	failModels         bool
	modelErrorCategory string
	memoryErr          error
	settleErr          error
	traceparents       []string
	onModelDecision    func()
}

func (r *decisionBattleRepository) CreateOrReuseDecision(_ context.Context, p ai.CreateDecisionParams) (ai.DecisionRecord, error) {
	r.traceparents = append(r.traceparents, p.Traceparent)
	record := ai.DecisionRecord{
		ID:             p.ID,
		BattleID:       p.BattleID,
		Attempt:        p.Attempt,
		FactionID:      p.FactionID,
		TargetTick:     p.TargetTick,
		Version:        1,
		Status:         "pending",
		ControllerType: p.ControllerType,
		ProfileID:      p.ProfileID,
		Provider:       p.Provider,
		Runtime:        p.Runtime,
		Observation:    p.Observation,
		CreatedAt:      time.Now(),
		ResolvedPlan:   p.Plan,
	}
	if p.Plan != nil {
		resolved := time.Now()
		record.Status, record.ResolvedAt = "accepted", &resolved
	}
	if p.ControllerType == ai.ControllerModel && r.failModels {
		record.Status = "failed"
		record.ErrorCategory = r.modelErrorCategory
	}
	if p.ControllerType == ai.ControllerModel && r.acceptModels {
		orders := []controller.RecruitmentOrder{{UnitType: p.Observation.Legal.Units[0].ID, Count: 1}}
		plan := controller.PlanProposal{Name: "model-stub", RecruitmentOrders: &orders, SpendOrder: []string{"upgrades", "recruitment"}}
		if len(p.Observation.Legal.Upgrades) > 0 {
			plan.UpgradeOrders = []string{p.Observation.Legal.Upgrades[0].ID}
		}
		record.Status = "accepted"
		record.ResolvedPlan = &plan
	}
	r.records[record.ID] = record
	if p.ControllerType == ai.ControllerModel && r.onModelDecision != nil {
		r.onModelDecision()
	}
	return record, nil
}

func TestDecisionWindowStopsWhenBattleWasStopped(t *testing.T) {
	job := testJob(20)
	for index := range job.Scenario.Factions {
		job.Scenario.Factions[index].Controller = battle.ControllerConfig{Type: ai.ControllerScripted}
	}
	job.Scenario.Factions[0].Controller = battle.ControllerConfig{Type: ai.ControllerModel, ProfileID: "profile", Provider: "codex-cli", Runtime: "cli"}
	simulation, err := battle.NewMatch(job.Lease.BattleID, job.Scenario, job.RequestedTicks)
	if err != nil {
		t.Fatal(err)
	}
	for range 9 {
		if _, err := simulation.Advance(); err != nil {
			t.Fatal(err)
		}
	}
	repository := &decisionBattleRepository{fakeBattleRepository: &fakeBattleRepository{}, records: map[string]ai.DecisionRecord{}, failModels: true, modelErrorCategory: "battle_stopped"}
	worker, _ := New(repository, repository, testWorkerConfig())
	if _, err := worker.resolveDecisionWindow(context.Background(), job.Lease, simulation); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("error = %v, want queue.ErrLeaseLost", err)
	}
	for _, record := range repository.records {
		if record.ControllerType == ai.ControllerModel && record.Status != "failed" {
			t.Fatalf("stopped decision was changed: %#v", record)
		}
	}
}

// CountPendingWindowDecisions counts the same window ListWindowDecisions returns, so
// the fake's pending count can never disagree with its records.
func (r *decisionBattleRepository) CountPendingWindowDecisions(ctx context.Context, battleID string, attempt int, targetTick uint64) (int, error) {
	records, err := r.ListWindowDecisions(ctx, battleID, attempt, targetTick)
	count := 0
	for _, record := range records {
		if record.Status == "pending" || record.Status == "running" {
			count++
		}
	}
	return count, err
}

func (r *decisionBattleRepository) ListWindowDecisions(_ context.Context, _ string, _ int, target uint64) ([]ai.DecisionRecord, error) {
	values := []ai.DecisionRecord{}
	for _, record := range r.records {
		if record.TargetTick == target {
			values = append(values, record)
		}
	}
	return values, nil
}

// SettleDecision keeps a plan that is there and gives a stopped battle's decision none, as the
// repository does.
func (r *decisionBattleRepository) SettleDecision(_ context.Context, id string, fallback controller.PlanProposal, source string) (ai.DecisionRecord, error) {
	if r.settleErr != nil {
		return ai.DecisionRecord{}, r.settleErr
	}
	record := r.records[id]
	if record.ResolvedPlan != nil || record.ErrorCategory == ai.CategoryBattleStopped {
		return record, nil
	}
	resolved := time.Now()
	record.Status, record.ResolvedPlan, record.FallbackSource, record.ResolvedAt = "fallback", &fallback, source, &resolved
	record.ErrorCategory = cmp.Or(record.ErrorCategory, "timeout")
	r.records[id] = record
	return record, nil
}

func TestDecisionWindowResolvesScriptedAndModelFallback(t *testing.T) {
	for _, model := range []bool{false, true} {
		t.Run(map[bool]string{false: "scripted", true: "model"}[model], func(t *testing.T) {
			runDecisionWindowFallbackCase(t, model)
		})
	}
}

func runDecisionWindowFallbackCase(t *testing.T, model bool) {
	t.Helper()
	job := testJob(20)
	job.Scenario.Ruleset.Buildings.CastleHealth = 100000
	for index := range job.Scenario.Factions {
		job.Scenario.Factions[index].Controller = battle.ControllerConfig{Type: ai.ControllerScripted}
		if model && index == 0 {
			job.Scenario.Factions[index].Controller = battle.ControllerConfig{Type: ai.ControllerModel, ProfileID: "profile", Provider: "openai", Runtime: "api"}
		}
	}
	simulation, err := battle.NewMatch(job.Lease.BattleID, job.Scenario, job.RequestedTicks)
	if err != nil {
		t.Fatal(err)
	}
	for range 9 {
		if _, err := simulation.Advance(); err != nil {
			t.Fatal(err)
		}
	}
	repository := &decisionBattleRepository{fakeBattleRepository: &fakeBattleRepository{}, records: map[string]ai.DecisionRecord{}, failModels: model}
	var logs bytes.Buffer
	worker, _ := NewWithLogger(repository, repository, testWorkerConfig(), slog.New(slog.NewJSONHandler(&logs, nil)))
	plans, err := worker.resolveDecisionWindow(context.Background(), job.Lease, simulation)
	if err != nil || len(plans) != 2 {
		t.Fatalf("plans=%#v err=%v", plans, err)
	}
	if _, err := simulation.AdvanceWithPlans(plans); err != nil {
		t.Fatal(err)
	}
	if simulation.State().Tick != 10 {
		t.Fatal(simulation.State().Tick)
	}
	assertDecisionLogs(t, logs.String(), model)
	assertNextWindowMemory(t, worker, repository, job, simulation, model)
	assertMemoryReadFailure(t, worker, repository, job, simulation, &logs)
}

func assertNextWindowMemory(t *testing.T, worker *Worker, repository *decisionBattleRepository, job *queue.Job, simulation *battle.Match, model bool) {
	t.Helper()

	for range 9 {
		if _, err := simulation.Advance(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := worker.resolveDecisionWindow(context.Background(), job.Lease, simulation); err != nil {
		t.Fatal(err)
	}

	assertHistoricalOutcomes(t, repository.records, job.Scenario.Factions[0].ID, model)
}

func assertHistoricalOutcomes(t *testing.T, records map[string]ai.DecisionRecord, modelFaction string, model bool) {
	t.Helper()
	for _, record := range records {
		if record.TargetTick != 20 {
			continue
		}
		if len(record.Observation.Memory) != 1 || record.Observation.Memory[0].TargetTick != 10 {
			t.Fatalf("history not frozen: %+v", record.Observation.Memory)
		}
		want := "accepted"
		if model && record.FactionID == modelFaction {
			want = "fallback"
		}
		if record.Observation.Memory[0].Status != want {
			t.Fatal("historical outcome mislabeled")
		}
	}
}

func assertMemoryReadFailure(t *testing.T, worker *Worker, repository *decisionBattleRepository, job *queue.Job, simulation *battle.Match, logs *bytes.Buffer) {
	t.Helper()

	repository.memoryErr = errors.New("memory unavailable")
	if err := worker.prepareDecision(context.Background(), job.Lease, simulation, job.Scenario.Factions[0].ID, 30, simulation.ScriptedPlans()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), "faction_memory_unavailable") {
		t.Fatal("memory failure not observable")
	}

}

func assertDecisionLogs(t *testing.T, logs string, model bool) {
	t.Helper()
	for _, expected := range []string{`"msg":"decision_window_started"`, `"msg":"decision_prepared"`, `"msg":"decision_resolved"`, `"msg":"decision_window_completed"`} {
		if !strings.Contains(logs, expected) {
			t.Fatalf("logs do not contain %s: %s", expected, logs)
		}
	}
	if model && (!strings.Contains(logs, `"decision_status":"fallback"`) || !strings.Contains(logs, `"error_category":"timeout"`)) {
		t.Fatalf("fallback fields missing: %s", logs)
	}
}

func (r *decisionBattleRepository) ListFactionMemory(_ context.Context, battleID string, attempt int, factionID string, beforeTick uint64) ([]ai.FactionMemoryEntry, error) {
	if r.memoryErr != nil {
		return nil, r.memoryErr
	}
	var records []ai.DecisionRecord
	for _, record := range r.records {
		records = append(records, record)
	}
	return briefing.BuildFactionMemory(records, nil, battleID, attempt, factionID, beforeTick), nil
}

func TestResolveDecisionRecordPlaysTheSettledPlan(t *testing.T) {
	job := testJob(20)
	simulation, err := battle.NewMatch(job.Lease.BattleID, job.Scenario, job.RequestedTicks)
	if err != nil {
		t.Fatal(err)
	}
	submitted := &controller.PlanProposal{Name: "model plan"}
	for name, tc := range map[string]struct {
		record     ai.DecisionRecord
		settleErr  error
		wantStatus string
		wantErr    error
	}{
		"plan of the model":     {record: ai.DecisionRecord{ControllerType: ai.ControllerModel, Status: "accepted", ResolvedPlan: submitted}, wantStatus: "accepted"},
		"no plan":               {record: ai.DecisionRecord{ControllerType: ai.ControllerModel, Status: "failed", ErrorCategory: "provider"}, wantStatus: "fallback"},
		"battle stopped":        {record: ai.DecisionRecord{ControllerType: ai.ControllerModel, Status: "failed", ErrorCategory: ai.CategoryBattleStopped}, wantErr: queue.ErrLeaseLost},
		"not stored":            {record: ai.DecisionRecord{ControllerType: ai.ControllerModel, Status: "running"}, settleErr: errWorkerRepository, wantErr: errWorkerRepository},
		"scripted is not asked": {record: ai.DecisionRecord{ControllerType: ai.ControllerScripted, Status: "accepted", ResolvedPlan: submitted}, settleErr: errWorkerRepository, wantStatus: "accepted"},
	} {
		tc.record.ID, tc.record.FactionID = "request", job.Scenario.Factions[0].ID
		repository := &decisionBattleRepository{fakeBattleRepository: &fakeBattleRepository{}, records: map[string]ai.DecisionRecord{"request": tc.record}, settleErr: tc.settleErr}
		worker, err := New(repository, repository, testWorkerConfig())
		if err != nil {
			t.Fatal(err)
		}
		resolved, err := worker.resolveDecisionRecord(context.Background(), simulation, 10, simulation.ScriptedPlans(), tc.record)
		if !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && (resolved.Status != tc.wantStatus || resolved.ResolvedPlan == nil)) {
			t.Errorf("%s: %+v %v", name, resolved, err)
		}
	}
	worker, _ := New(&fakeBattleRepository{}, nil, testWorkerConfig())
	if _, err := worker.resolveDecisionRecord(context.Background(), simulation, 10, nil, ai.DecisionRecord{ControllerType: ai.ControllerScripted}); err == nil {
		t.Error("a decision without a plan was played")
	}
}

func TestScriptedPlansMeetTheRulesOfEveryPlan(t *testing.T) {
	observation := ai.DecisionContext{ExpectedVersion: 1, TargetTick: 10, Legal: ai.LegalChoices{ActionKinds: []string{"attack"}}}
	params := ai.CreateDecisionParams{ID: "request", FactionID: "a", TargetTick: 10, Observation: observation}
	if plan, err := scriptedPlan(params, controller.PlanProposal{Name: "advance"}); err != nil || plan.Name != "advance" {
		t.Fatalf("plan %+v %v", plan, err)
	}
	if _, err := scriptedPlan(params, controller.PlanProposal{Name: "advance", ActionWeights: map[string]int64{"fly": 1000}}); err == nil {
		t.Fatal("an unknown action was accepted")
	}
}

func (r *fakeBattleRepository) FailExhaustedBattles(context.Context, int) error { return nil }
func (r *fakeBattleRepository) ExpireBattles(context.Context) error             { return nil }

// Expiry must run even when claiming work is blocked, and stop with the worker.
type expiryTestRepository struct {
	*fakeBattleRepository
	swept chan struct{}
}

func (r *expiryTestRepository) ExpireBattles(context.Context) error {
	close(r.swept)
	return errWorkerRepository
}
func TestWorkerSweepsIndependentlyOfClaims(t *testing.T) {
	repository := &expiryTestRepository{fakeBattleRepository: &fakeBattleRepository{claimErr: errWorkerRepository}, swept: make(chan struct{})}
	worker, _ := New(repository, nil, testWorkerConfig())
	ctx, cancel := context.WithCancel(context.Background())
	done := runWorker(ctx, worker)
	select {
	case <-repository.swept:
	case <-time.After(5 * time.Second):
		t.Error("expiry did not run")
	}
	cancel()
	waitForRun(t, done)
}
