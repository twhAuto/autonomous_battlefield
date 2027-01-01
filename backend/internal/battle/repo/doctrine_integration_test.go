// Exercises faction doctrine persistence and tick-zero decisions against PostgreSQL.

package repo

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/prompts"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	factions "github.com/twhAuto/autonomous_battlefield/backend/internal/faction"
	factionrepo "github.com/twhAuto/autonomous_battlefield/backend/internal/faction/repo"
	factionservice "github.com/twhAuto/autonomous_battlefield/backend/internal/faction/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
)

func TestDoctrinePersistenceAndTickZeroAgainstPostgres(t *testing.T) {
	ctx, db := integrationDatabase(t)
	ctx = authn.WithActor(ctx, authn.Actor{ID: "test-admin", Role: authn.Admin})
	id := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM factions WHERE id=$1`, id) })
	checkDoctrineProfileRoundTrip(t, ctx, db, id)
	checkLegacyFactionGetsDefaultDoctrine(t, ctx, db)
	checkOpeningDecisionIsAcceptedOnce(t, ctx, db, id)
}

// checkDoctrineProfileRoundTrip creates and updates a faction through the service and
// reads the doctrine back from the repository and the service list.
func checkDoctrineProfileRoundTrip(t *testing.T, ctx context.Context, db *pgxpool.Pool, id string) {
	t.Helper()
	profiles := factionservice.NewService(factionrepo.NewPostgres(db), noRulesets{})
	if err := profiles.CreateFaction(ctx, factionservice.ProfileInput{ID: id, Name: " A ", Doctrine: " Scout "}); err != nil {
		t.Fatal(err)
	}
	if err := profiles.UpdateFaction(ctx, factionservice.ProfileInput{ID: id, Name: "B", Doctrine: "Defend"}); err != nil {
		t.Fatal(err)
	}
	stored, err := factionrepo.NewPostgres(db).GetFaction(ctx, id)
	if err != nil || stored.Doctrine != "Defend" || stored.Name != "B" {
		t.Fatalf("profile=%+v %v", stored, err)
	}
	if got := listedDoctrine(t, ctx, profiles, id); got != stored.Doctrine {
		t.Fatalf("listed doctrine = %q, want %q", got, stored.Doctrine)
	}
}

// listedDoctrine finds a faction in the paged list, which other tests' factions share.
func listedDoctrine(t *testing.T, ctx context.Context, profiles factionservice.Service, id string) string {
	t.Helper()
	input := factionservice.ListInput{Limit: 100}
	for {
		page, err := profiles.ListFactions(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range page.Factions {
			if p.ID == id {
				return p.Doctrine
			}
		}
		if page.NextCursor == nil {
			t.Fatalf("faction %s is not listed", id)
		}
		input.Cursor = *page.NextCursor
	}
}

// checkLegacyFactionGetsDefaultDoctrine exercises the migration's default on a
// legacy-style INSERT while retaining its data.
func checkLegacyFactionGetsDefaultDoctrine(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	legacy := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM factions WHERE id=$1`, legacy) })
	if _, err := db.Exec(ctx, `INSERT INTO factions(id,name,ruleset_id,blueprint) VALUES($1,'Legacy','old','{"units":[]}'::jsonb)`, legacy); err != nil {
		t.Fatal(err)
	}
	old, err := factionrepo.NewPostgres(db).GetFaction(ctx, legacy)
	if err != nil || old.Doctrine != factions.BalancedDoctrine || old.RulesetID != "old" {
		t.Fatalf("legacy %+v %v", old, err)
	}
}

// checkOpeningDecisionIsAcceptedOnce submits a tick-zero decision twice and saves the
// opening tick twice: the decision stops being pending and only one event is stored.
func checkOpeningDecisionIsAcceptedOnce(t *testing.T, ctx context.Context, db *pgxpool.Pool, factionID string) {
	t.Helper()
	repo := componentsOn(t, db)
	battleID := randomUUID(t)
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM battle_runs WHERE id=$1`, battleID) })
	job := createAndClaimBattle(t, ctx, repo, battleID)
	orders := []controller.RecruitmentOrder{}
	plan := controller.PlanProposal{Name: "save", RecruitmentOrders: &orders}
	params := ai.CreateDecisionParams{
		ID:                randomUUID(t),
		BattleID:          battleID,
		Attempt:           job.Lease.Attempt,
		FactionID:         factionID,
		TargetTick:        0,
		ControllerType:    ai.ControllerModel,
		ProfileID:         "opening-" + battleID,
		Runtime:           "api",
		Timeout:           time.Minute,
		Observation:       ai.DecisionContext{Opening: true, Doctrine: "Scout"},
		ObservationHash:   "opening",
		PromptVersion:     prompts.Version,
		ToolSchemaVersion: ai.ToolSchema,
	}
	record, err := repo.engine.CreateOrReuseDecision(ctx, params)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.Exec(context.Background(), `DELETE FROM agent_tasks WHERE id=$1`, record.ID) })
	if _, err := tasks.NewStore(repo.gateway.db).Claim(ctx, tasks.Worker{ID: "worker", Runtime: "api", Types: []string{jobs.DecisionType}, ProfileIDs: []string{params.ProfileID}}); err != nil {
		t.Fatal(err)
	}
	requirePendingDecisions(t, ctx, repo, job.Lease, 1)
	submission := ai.PlanSubmission{RequestID: record.ID, ExpectedVersion: record.Version, TargetTick: 0, IdempotencyKey: "opening", Plan: plan}
	for range 2 {
		result, err := repo.gateway.SubmitDecisionPlan(ctx, submission)
		if err != nil || !result.Accepted {
			t.Fatalf("submit %+v %v", result, err)
		}
	}
	requirePendingDecisions(t, ctx, repo, job.Lease, 0)
	transition := game.Transition{Tick: 0, State: game.State{BattleID: battleID, OpeningComplete: true}, Events: []game.Event{{Sequence: 1, Tick: 0, Type: "opening_completed", Data: map[string]any{}}}}
	for range 2 {
		if err := repo.engine.SaveTick(ctx, job.Lease, transition, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	events, err := repo.api.ListBattleEvents(ctx, battleID, job.Lease.Attempt, 0, 100, true)
	if err != nil || len(events) != 1 {
		t.Fatalf("duplicate opening events: %d %v", len(events), err)
	}
}

func requirePendingDecisions(t *testing.T, ctx context.Context, repo components, lease queue.Lease, want int) {
	t.Helper()
	pending, err := repo.engine.CountPendingWindowDecisions(ctx, lease.BattleID, lease.Attempt, 0)
	if err != nil || pending != want {
		t.Fatalf("pending decisions = %d, %v; want %d", pending, err, want)
	}
}

// noRulesets satisfies the faction service's catalog; this test lists no rulesets.
type noRulesets struct{}

func (noRulesets) Rulesets() []game.Ruleset { return nil }
