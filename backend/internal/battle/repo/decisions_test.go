// Checks what readers see of a decision, reported database errors, and scoped memory queries.
// decisions_integration_test.go checks the decisions themselves against PostgreSQL.

package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/briefing"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

// decisionTestRow is a stored decision that its task answered, or that is still waiting when
// it has no plan.
func decisionTestRow(plan *controller.PlanProposal) battleRow {
	observation, _ := json.Marshal(ai.DecisionContext{RequestID: "11111111-1111-1111-1111-111111111111", Legal: ai.LegalChoices{ActionKinds: []string{"attack", "defend"}}})
	status, taskStatus := "pending", tasks.StatusQueued
	var planJSON []byte
	if plan != nil {
		status, taskStatus = "accepted", tasks.StatusSucceeded
		planJSON, _ = json.Marshal(plan)
	}
	now := time.Now()
	return func(destinations ...any) error {
		return assignBattleValues(destinations, []any{
			"11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222", 1, "33333333-3333-3333-3333-333333333333", uint64(10), int64(1), status, taskStatus,
			"model", "profile", "openai", "api", "model", "low", "prompt-v1", ai.ToolSchema,
			observation, "hash", planJSON, "", "",
			[]byte(`{"requests":1}`), []byte(`{"safe":true}`), now, &now, (*time.Time)(nil), (*time.Time)(nil), (*time.Time)(nil),
		})
	}
}

// What readers see comes from the decision once it is settled, and from its task before that.
func TestDecisionStatusAndCategoryForReaders(t *testing.T) {
	for _, tc := range []struct{ stored, task, want string }{
		{"pending", tasks.StatusQueued, "pending"},
		{"pending", tasks.StatusRunning, "running"},
		{"pending", tasks.StatusSucceeded, "accepted"},
		{"pending", tasks.StatusFailed, "failed"},
		{"pending", "", "failed"},
		{"accepted", tasks.StatusSucceeded, "accepted"},
		{"accepted", "", "accepted"},
		{"fallback", tasks.StatusFailed, "fallback"},
	} {
		if got := decisionStatus(tc.stored, tc.task); got != tc.want {
			t.Errorf("%s decision with %q task: %s, want %s", tc.stored, tc.task, got, tc.want)
		}
	}
	for stored, want := range map[string]string{
		"": "", "provider": "provider", tasks.CategoryTimeout: "timeout",
		tasks.CategoryRunLimit: "decision_budget", tasks.CategoryNoSubmission: "plan_not_submitted", tasks.CategoryQueueTimeout: "timeout",
	} {
		if got := decisionCategory(stored); got != want {
			t.Errorf("%q: %q, want %q", stored, got, want)
		}
	}
}

func TestDecisionCallsReportDatabaseErrors(t *testing.T) {
	ctx := context.Background()
	failing := battleRow(func(...any) error { return errDatabase })
	for name, call := range map[string]func(*Postgres) error{
		"create": func(r *Postgres) error { _, err := r.CreateOrReuseDecision(ctx, ai.CreateDecisionParams{}); return err },
		"get":    func(r *Postgres) error { _, err := r.GetDecision(ctx, "id"); return err },
		"window": func(r *Postgres) error { _, err := r.ListWindowDecisions(ctx, "battle", 1, 10); return err },
		"battle": func(r *Postgres) error { _, err := r.ListBattleDecisions(ctx, "battle", 1); return err },
		"settle": func(r *Postgres) error {
			_, err := r.SettleDecision(ctx, "id", controller.PlanProposal{}, "previous_plan")
			return err
		},
		"submit": func(r *Postgres) error {
			_, err := r.SubmitDecisionPlan(ctx, ai.PlanSubmission{RequestID: "11111111-1111-1111-1111-111111111111"})
			return err
		},
	} {
		db := &battleDB{row: failing, execErr: errDatabase, queryErr: errDatabase}
		if err := call(NewPostgres(db)); !errors.Is(err, errDatabase) {
			t.Errorf("%s: %v", name, err)
		}
		if db.committed != 0 {
			t.Errorf("%s: committed after an error", name)
		}
	}
	for name, call := range map[string]func(*Postgres) error{
		"create": func(r *Postgres) error { _, err := r.CreateOrReuseDecision(ctx, ai.CreateDecisionParams{}); return err },
		"settle": func(r *Postgres) error {
			_, err := r.SettleDecision(ctx, "id", controller.PlanProposal{}, "previous_plan")
			return err
		},
		"stop":    func(r *Postgres) error { return r.StopBattle(ctx, "id") },
		"requeue": func(r *Postgres) error { return r.RequeueBattle(ctx, queue.Lease{}) },
		"expire":  func(r *Postgres) error { return r.ExpireBattles(ctx) },
	} {
		if err := call(NewPostgres(&battleDB{beginErr: errDatabase})); !errors.Is(err, errDatabase) {
			t.Errorf("%s without a transaction: %v", name, err)
		}
	}
}

func TestFactionMemoryQueryScopesAndLimitsBeforeRead(t *testing.T) {
	decisions := &battleRows{scans: []battleRow{decisionTestRow(&controller.PlanProposal{Name: "reserve", ReserveGold: 10})}}
	events := &battleRows{scans: []battleRow{func(destinations ...any) error {
		return assignBattleValues(destinations, []any{uint64(12), "production_skipped", "33333333-3333-3333-3333-333333333333", "construction", "maximum_reached"})
	}}}
	db := &battleDB{rowsQueue: []pgx.Rows{decisions, events}}
	got, err := NewPostgres(db).ListFactionMemory(context.Background(), "22222222-2222-2222-2222-222222222222", 1, "33333333-3333-3333-3333-333333333333", 20)
	if err != nil || len(got) != 1 || got[0].Plan.ReserveGold != 10 {
		t.Fatalf("memory=%+v err=%v", got, err)
	}
	if outcome := got[0].Outcome; outcome == nil || len(outcome.Skipped) != 1 || outcome.Skipped[0].Count != 1 {
		t.Fatalf("plan outcome missing: %+v", got[0].Outcome)
	}
	assertMemoryQueriesScoped(t, db)
	db.queryErr = errors.New("unavailable")
	if _, err := NewPostgres(db).ListFactionMemory(context.Background(), "b", 1, "f", 20); err == nil {
		t.Fatal("query failure lost")
	}
	db.queryErr = nil
	db.rows = &battleRows{scans: []battleRow{func(...any) error { return errors.New("scan") }}}
	if _, err := NewPostgres(db).ListFactionMemory(context.Background(), "b", 1, "f", 20); err == nil {
		t.Fatal("scan failure lost")
	}
}

// The decision read is scoped and limited; the outcome read covers only its windows.
func assertMemoryQueriesScoped(t *testing.T, db *battleDB) {
	t.Helper()
	if len(db.queries) != 2 {
		t.Fatalf("queries = %v", db.queries)
	}
	for _, part := range []string{"d.battle_id=$1", "d.attempt=$2", "d.faction_id=$3", "d.target_tick<$4", "ORDER BY d.target_tick DESC LIMIT $5"} {
		if !strings.Contains(db.queries[0], part) {
			t.Fatalf("unscoped query: %s", db.queries[0])
		}
	}
	if args := db.queryArgLog[0]; len(args) != 5 || args[4] != briefing.FactionMemoryLimit {
		t.Fatal("unbounded query")
	}
	for _, part := range []string{"battle_events", "battle_id=$1", "attempt=$2", "tick>=$3", "tick<$4"} {
		if !strings.Contains(db.queries[1], part) {
			t.Fatalf("unscoped outcome query: %s", db.queries[1])
		}
	}
	if args := db.queryArgLog[1]; len(args) != 4 || args[2] != uint64(10) || args[3] != uint64(20) {
		t.Fatalf("outcome window args = %v", args)
	}
}

func TestCountPendingWindowDecisions(t *testing.T) {
	db := &battleDB{row: battleRow(func(destinations ...any) error {
		*(destinations[0].(*int)) = 2
		return nil
	})}
	count, err := NewPostgres(db).CountPendingWindowDecisions(context.Background(), "battle", 1, 10)
	if err != nil || count != 2 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	// The poll must stay cheap: count open tasks only, never the frozen observations.
	if !strings.Contains(db.queryRowSQL, "count(*)") || !strings.Contains(db.queryRowSQL, "t.status IN ('queued','running')") || strings.Contains(db.queryRowSQL, "observation") {
		t.Fatalf("query=%s", db.queryRowSQL)
	}
	want := errors.New("database")
	if _, err := NewPostgres(&battleDB{row: battleRow(func(...any) error { return want })}).CountPendingWindowDecisions(context.Background(), "battle", 1, 10); !errors.Is(err, want) {
		t.Fatal(err)
	}
}
