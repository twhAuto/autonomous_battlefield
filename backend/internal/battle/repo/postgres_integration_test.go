// Exercises the battle lifecycle, expired lease recovery, stale-worker rejection,
// exhausted attempts, and graceful requeues that keep the attempt budget against
// PostgreSQL.

package repo

import (
	"context"
	"crypto/rand"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	battleservice "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/service"
	battle "github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/postgrestest"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

func TestBattleRepositoryLifecycleAgainstPostgres(t *testing.T) {
	ctx, db := integrationDatabase(t)

	battleID := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM battle_runs WHERE id = $1`, battleID) })
	repo := componentsOn(t, db)
	job := createAndClaimBattle(t, ctx, repo, battleID)
	if job.Lease.BattleID != battleID || job.Lease.Attempt != 1 {
		t.Fatalf("claimed job = %#v", job)
	}
	if _, err := repo.engine.ClaimBattle(ctx, "worker-2", 30*time.Second, 3); err != queue.ErrNoBattleAvailable {
		t.Fatalf("second ClaimBattle() error = %v, want ErrNoBattleAvailable", err)
	}

	tick := battle.Transition{Tick: 1, Events: []battle.Event{{Sequence: 1, Tick: 1, Type: "tick_completed", Data: map[string]any{"tick": uint64(1)}}}}
	if err := repo.engine.SaveTick(ctx, job.Lease, tick, 30*time.Second); err != nil {
		t.Fatalf("SaveTick() returned an error: %v", err)
	}
	events, err := repo.api.ListBattleEvents(ctx, battleID, 1, 0, 100, true)
	if err != nil {
		t.Fatalf("ListBattleEvents() returned an error: %v", err)
	}
	if len(events) != 1 || events[0].Sequence != 1 {
		t.Fatalf("events = %#v", events)
	}
	afterCursor, err := repo.api.ListBattleEvents(ctx, battleID, 1, 1, 100, false)
	if err != nil {
		t.Fatalf("ListBattleEvents(after cursor) returned an error: %v", err)
	}
	if len(afterCursor) != 0 {
		t.Fatalf("events after sequence 1 = %#v, want empty", afterCursor)
	}

	result := battle.Result{Reason: "tick_limit", TicksRun: 2}
	completion := battle.Transition{Tick: 2, Finished: true, Result: &result, Events: []battle.Event{{Sequence: 2, Tick: 2, Type: "battle_completed", Data: map[string]any{"reason": "tick_limit"}}}}
	if err := repo.engine.CompleteBattle(ctx, job.Lease, completion); err != nil {
		t.Fatalf("CompleteBattle() returned an error: %v", err)
	}
	run, err := repo.api.GetBattle(ctx, battleID)
	if err != nil {
		t.Fatalf("GetBattle() returned an error: %v", err)
	}
	if run.Status != "completed" || run.CurrentTick != 2 || run.Result == nil || run.Result.Reason != "tick_limit" {
		t.Fatalf("run = %#v", run)
	}
	if err := repo.engine.RequeueBattle(ctx, job.Lease); err != queue.ErrLeaseLost {
		t.Fatalf("stale RequeueBattle() error = %v, want ErrBattleLeaseLost", err)
	}
}

func createAndClaimBattle(t *testing.T, ctx context.Context, repo components, battleID string) *queue.Job {
	t.Helper()
	scenario := repositoryTestScenario()
	if err := repo.api.CreateBattle(ctx, battleservice.CreateBattleParams{ID: battleID, ScenarioID: scenario.ID, ScenarioDigest: "digest", ScenarioSnapshot: scenario, RequestedTicks: 2}); err != nil {
		t.Fatalf("CreateBattle() returned an error: %v", err)
	}
	job, err := repo.engine.ClaimBattle(ctx, "worker-1", 30*time.Second, 3)
	if err != nil {
		t.Fatalf("ClaimBattle() returned an error: %v", err)
	}
	return job
}

func TestBattleRepositoryReclaimsExpiredLeaseAndRejectsStaleWorker(t *testing.T) {
	ctx, db := integrationDatabase(t)
	battleID := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM battle_runs WHERE id = $1`, battleID) })
	repo := componentsOn(t, db)
	scenario := repositoryTestScenario()
	if err := repo.api.CreateBattle(ctx, battleservice.CreateBattleParams{ID: battleID, ScenarioID: scenario.ID, ScenarioDigest: "digest", ScenarioSnapshot: scenario, RequestedTicks: 2}); err != nil {
		t.Fatalf("CreateBattle() returned an error: %v", err)
	}
	first, err := repo.engine.ClaimBattle(ctx, "worker-1", time.Millisecond, 3)
	if err != nil {
		t.Fatalf("first ClaimBattle() returned an error: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	second, err := repo.engine.ClaimBattle(ctx, "worker-2", time.Second, 3)
	if err != nil {
		t.Fatalf("second ClaimBattle() returned an error: %v", err)
	}
	if second.Lease.Attempt != 2 || second.Lease.Owner != "worker-2" {
		t.Fatalf("reclaimed lease = %#v", second.Lease)
	}
	if err := repo.engine.HeartbeatBattle(ctx, first.Lease, time.Second); err != queue.ErrLeaseLost {
		t.Fatalf("stale HeartbeatBattle() error = %v, want ErrBattleLeaseLost", err)
	}
	if err := repo.engine.RequeueBattle(ctx, second.Lease); err != nil {
		t.Fatalf("RequeueBattle() returned an error: %v", err)
	}
	// Stopping the second attempt must not explain away the lease that the first one lost.
	if err := repo.api.StopBattle(ctx, battleID); err != nil {
		t.Fatalf("StopBattle() returned an error: %v", err)
	}
	for lease, want := range map[queue.Lease]bool{first.Lease: false, second.Lease: true} {
		if stopped, err := repo.engine.BattleStopped(ctx, lease); err != nil || stopped != want {
			t.Errorf("BattleStopped(attempt %d) = %t, %v, want %t", lease.Attempt, stopped, err, want)
		}
	}
}

func TestBattleRepositoryFailsExhaustedAttempts(t *testing.T) {
	ctx, db := integrationDatabase(t)
	battleID := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM battle_runs WHERE id = $1`, battleID) })
	repo := componentsOn(t, db)
	scenario := repositoryTestScenario()
	if err := repo.api.CreateBattle(ctx, battleservice.CreateBattleParams{ID: battleID, ScenarioID: scenario.ID, ScenarioDigest: "digest", ScenarioSnapshot: scenario, RequestedTicks: 2}); err != nil {
		t.Fatalf("CreateBattle() returned an error: %v", err)
	}
	if _, err := repo.engine.ClaimBattle(ctx, "worker-1", time.Millisecond, 1); err != nil {
		t.Fatalf("ClaimBattle() returned an error: %v", err)
	}
	time.Sleep(10 * time.Millisecond)
	if err := repo.engine.FailExhaustedBattles(ctx, 1); err != nil {
		t.Fatalf("FailExhaustedBattles() returned an error: %v", err)
	}
	if _, err := repo.engine.ClaimBattle(ctx, "worker-2", time.Second, 1); err != queue.ErrNoBattleAvailable {
		t.Fatalf("second ClaimBattle() error = %v, want ErrNoBattleAvailable", err)
	}
	run, err := repo.api.GetBattle(ctx, battleID)
	if err != nil {
		t.Fatalf("GetBattle() returned an error: %v", err)
	}
	if run.Status != "failed" || run.ErrorCode == nil || *run.ErrorCode != "attempts_exhausted" {
		t.Fatalf("run = %#v, want attempts-exhausted failure", run)
	}
}

func TestBattleRepositoryGracefulRequeuesKeepAttemptBudget(t *testing.T) {
	ctx, db := integrationDatabase(t)
	battleID := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM battle_runs WHERE id = $1`, battleID) })
	repo := componentsOn(t, db)
	const maxAttempts = 2
	scenario := repositoryTestScenario()
	if err := repo.api.CreateBattle(ctx, battleservice.CreateBattleParams{ID: battleID, ScenarioID: scenario.ID, ScenarioDigest: "digest", ScenarioSnapshot: scenario, RequestedTicks: 2}); err != nil {
		t.Fatalf("CreateBattle() returned an error: %v", err)
	}
	const restarts = 5
	for attempt := 1; attempt <= restarts; attempt++ {
		runTickAndRequeueGracefully(t, ctx, repo, attempt, maxAttempts)
	}

	job := claimAttempt(t, ctx, repo, "worker-2", 30*time.Second, restarts+1, maxAttempts)
	result := battle.Result{Reason: "tick_limit", TicksRun: 2}
	completion := battle.Transition{Tick: 2, Finished: true, Result: &result, Events: []battle.Event{{Sequence: 1, Tick: 2, Type: "battle_completed", Data: map[string]any{"reason": "tick_limit"}}}}
	if err := repo.engine.CompleteBattle(ctx, job.Lease, completion); err != nil {
		t.Fatalf("CompleteBattle() returned an error: %v", err)
	}
	run, err := repo.api.GetBattle(ctx, battleID)
	if err != nil {
		t.Fatalf("GetBattle() returned an error: %v", err)
	}
	if run.Status != "completed" || run.Attempt != restarts+1 {
		t.Fatalf("run status = %q attempt = %d, want completed attempt %d", run.Status, run.Attempt, restarts+1)
	}
	for attempt := 1; attempt <= restarts; attempt++ {
		events, err := repo.api.ListBattleEvents(ctx, battleID, attempt, 0, 100, false)
		if err != nil || len(events) != 1 || events[0].Type != "tick_completed" {
			t.Fatalf("attempt %d events = %#v, %v; want its own tick", attempt, events, err)
		}
	}
}

// runTickAndRequeueGracefully claims the next attempt, persists one tick, and hands the
// battle back as a graceful shutdown would, checking the requeue cannot be repeated.
func runTickAndRequeueGracefully(t *testing.T, ctx context.Context, repo components, attempt, maxAttempts int) {
	t.Helper()
	if err := repo.engine.FailExhaustedBattles(ctx, maxAttempts); err != nil {
		t.Fatalf("FailExhaustedBattles() returned an error: %v", err)
	}
	job := claimAttempt(t, ctx, repo, "worker-1", 30*time.Second, attempt, maxAttempts)
	tick := battle.Transition{Tick: 1, Events: []battle.Event{{Sequence: 1, Tick: 1, Type: "tick_completed", Data: map[string]any{"tick": uint64(1)}}}}
	if err := repo.engine.SaveTick(ctx, job.Lease, tick, 30*time.Second); err != nil {
		t.Fatalf("SaveTick(attempt %d) returned an error: %v", attempt, err)
	}
	if err := repo.engine.RequeueBattle(ctx, job.Lease); err != nil {
		t.Fatalf("RequeueBattle(attempt %d) returned an error: %v", attempt, err)
	}
	if err := repo.engine.RequeueBattle(ctx, job.Lease); err != queue.ErrLeaseLost {
		t.Fatalf("repeated RequeueBattle(attempt %d) error = %v, want ErrBattleLeaseLost", attempt, err)
	}
}

func claimAttempt(t *testing.T, ctx context.Context, repo components, workerID string, lease time.Duration, attempt, maxAttempts int) *queue.Job {
	t.Helper()
	job, err := repo.engine.ClaimBattle(ctx, workerID, lease, maxAttempts)
	if err != nil {
		t.Fatalf("ClaimBattle(attempt %d) returned an error: %v", attempt, err)
	}
	if job.Lease.Attempt != attempt {
		t.Fatalf("claimed attempt = %d, want %d", job.Lease.Attempt, attempt)
	}
	return job
}

func TestBattleRepositoryExpiredLeasesExhaustAfterGracefulRequeue(t *testing.T) {
	ctx, db := integrationDatabase(t)
	battleID := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM battle_runs WHERE id = $1`, battleID) })
	repo := componentsOn(t, db)
	const maxAttempts = 2
	requeued := createAndClaimBattle(t, ctx, repo, battleID)
	if err := repo.engine.RequeueBattle(ctx, requeued.Lease); err != nil {
		t.Fatalf("RequeueBattle() returned an error: %v", err)
	}

	var stale *queue.Job
	for attempt := 2; attempt <= 3; attempt++ {
		if err := repo.engine.FailExhaustedBattles(ctx, maxAttempts); err != nil {
			t.Fatalf("FailExhaustedBattles() returned an error: %v", err)
		}
		stale = claimAttempt(t, ctx, repo, fmt.Sprintf("crashing-worker-%d", attempt), time.Millisecond, attempt, maxAttempts)
		time.Sleep(10 * time.Millisecond)
	}
	if err := repo.engine.FailExhaustedBattles(ctx, maxAttempts); err != nil {
		t.Fatalf("FailExhaustedBattles() returned an error: %v", err)
	}
	if _, err := repo.engine.ClaimBattle(ctx, "worker-3", time.Second, maxAttempts); err != queue.ErrNoBattleAvailable {
		t.Fatalf("ClaimBattle() after two expired leases error = %v, want ErrNoBattleAvailable", err)
	}
	if err := repo.engine.RequeueBattle(ctx, stale.Lease); err != queue.ErrLeaseLost {
		t.Fatalf("stale RequeueBattle() error = %v, want ErrBattleLeaseLost", err)
	}
	run, err := repo.api.GetBattle(ctx, battleID)
	if err != nil {
		t.Fatalf("GetBattle() returned an error: %v", err)
	}
	if run.Status != "failed" || run.ErrorCode == nil || *run.ErrorCode != "attempts_exhausted" {
		t.Fatalf("run = %#v, want attempts-exhausted failure", run)
	}
}

// integrationDatabase returns the shared test database as its owner, for fixtures and cleanup.
func integrationDatabase(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	if _, err := postgres.Migrate(ctx, url, migrations.Files, 5*time.Second); err != nil {
		t.Fatalf("postgres.Migrate() returned an error: %v", err)
	}
	db, err := postgres.Connect(ctx, url, postgres.Options{MaxConnections: 4, MinConnections: 0, MaxConnectionLifetime: time.Minute})
	if err != nil {
		t.Fatalf("postgres.Connect() returned an error: %v", err)
	}
	t.Cleanup(db.Close)
	return ctx, db
}

func repositoryTestScenario() battle.Scenario {
	plan := controller.PlanProposal{Name: "attack", ActionWeights: map[string]int64{battle.ActionAttack: 1000}}
	blueprint := battle.Blueprint{Units: []battle.UnitSelection{{Type: "vanguard", Count: 1}}, RecruitmentPriority: []string{"vanguard"}}
	ruleset := battle.Ruleset{
		ID:           "castle-siege-v1",
		Version:      "1",
		DesignBudget: 120,
		StartingGold: 60,
		Units:        []battle.UnitType{{ID: "vanguard", Cost: 35, Health: 10, Attack: 5, Speed: 2, Movement: 1, Range: 1, Vision: 2}},
		Upgrades:     []battle.Upgrade{{ID: "arsenal", Cost: 20, AttackBonus: 2}},
		Buildings: battle.BuildingRules{
			CastleHealth:        300,
			CastleDefense:       8,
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
	return battle.Scenario{
		ID: "integration", RulesVersion: "1", RulesetID: ruleset.ID, DecisionIntervalTicks: 10, Map: gameMap, Ruleset: ruleset,
		Factions: []battle.FactionSetup{
			{ID: "faction-a", Name: "A", Blueprint: blueprint, FallbackPlan: plan, ScriptedPlans: []controller.PlanProposal{plan}},
			{ID: "faction-b", Name: "B", Blueprint: blueprint, FallbackPlan: plan, ScriptedPlans: []controller.PlanProposal{plan}},
		},
	}
}

func randomUUID(t *testing.T) string {
	t.Helper()
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		t.Fatalf("rand.Read() returned an error: %v", err)
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		bytes[0:4], bytes[4:6], bytes[6:8], bytes[8:10], bytes[10:16])
}

// components is the repository as each service has it, on connections that hold only the rights
// of that service's role.
type components struct{ api, engine, gateway *Postgres }

func componentsOn(t *testing.T, db *pgxpool.Pool) components {
	t.Helper()
	as := func(role string) *Postgres { return NewPostgres(postgrestest.As(t, db, role)) }
	return components{as("battlefield_api"), as("battlefield_engine"), as("battlefield_ai_gateway")}
}
