// Exercises the analytics battle read against PostgreSQL in a private schema: filters,
// result and controller decoding, and decision totals from the final attempt only.

package repo

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/analytics"
	analyticsservice "github.com/twhAuto/autonomous_battlefield/backend/internal/analytics/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/postgrestest"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

const (
	recentBattle = "00000000-0000-4000-8000-000000000001"
	olderBattle  = "00000000-0000-4000-8000-000000000002"
	runningOne   = "00000000-0000-4000-8000-000000000003"
	factionA     = "00000000-0000-4000-8000-0000000000aa"
	factionB     = "00000000-0000-4000-8000-0000000000bb"
	leagueID     = "00000000-0000-4000-8000-0000000000cc"
)

func privateDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := fmt.Sprintf("analytics_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal("test database URL is not a URL")
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	if _, err := postgres.Migrate(ctx, parsed.String(), migrations.Files, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	db, err := postgres.Connect(ctx, parsed.String(), postgres.Options{MaxConnections: 2, MaxConnectionLifetime: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func exec(t *testing.T, db *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func seed(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	snapshot := func(rules string) string {
		return fmt.Sprintf(
			`{"rulesVersion":%q,"factions":[{"id":%q,"name":"Amber","controller":{"type":"model","profileId":"claude","modelIdentifier":"sonnet",`+
				`"reasoningEffort":"low"}},{"id":%q,"name":"Basalt","controller":{"type":"scripted"}}]}`,
			rules,
			factionA,
			factionB,
		)
	}
	result := fmt.Sprintf(
		`{"winnerFactionId":%q,"reason":"castle_destroyed","ticksRun":120,"factions":[{"factionId":%q,"castleHealth":80,"unitTypes":[{"unitType":"knight","recruited":3}]},{"factionId":%q}]}`,
		factionA,
		factionA,
		factionB,
	)
	insert := `INSERT INTO battle_runs(id,scenario_id,scenario_digest,scenario_snapshot,requested_ticks,owner_id,initial_state,current_state,admission_exempt,status,attempt,result,completed_at)
		VALUES($1,'frontier-siege','d',$2,500,'admin','{}','{}',true,$3,$4,$5,$6)`
	now := time.Now()
	exec(t, db, insert, recentBattle, snapshot("9"), "completed", 2, result, now)
	exec(t, db, insert, olderBattle, snapshot("8"), "completed", 1, result, now.Add(-240*time.Hour))
	exec(t, db, insert, runningOne, snapshot("9"), "running", 1, nil, nil)
	created := now.Add(-time.Hour)
	asked := func(id string, attempt, tick int, status string, invalid int, usage string, latency time.Duration) {
		task, answer := "succeeded", new("{}")
		if status == "fallback" {
			task, answer = "failed", nil
		}
		exec(t, db, `INSERT INTO agent_tasks(id,type,owner_id,status,profile_id,runtime,run_seconds,expires_at,answer,invalid_answers,usage)
			VALUES($1,'battle_decision','admin',$2,'claude','cli',60,now(),$3,$4,$5)`, id, task, answer, invalid, usage)
		exec(t, db, `INSERT INTO battle_decisions(id,battle_id,attempt,faction_id,target_tick,status,controller_type,prompt_version,tool_schema_version,
				observation,observation_hash,resolved_plan,created_at,resolved_at)
			VALUES($1,$2,$3,$4,$5,$6,'model','v','v','{}','h','{}',$7,$8)`, id, recentBattle, attempt, factionA, tick, status, created, created.Add(latency))
	}
	asked("00000000-0000-4000-8000-00000000d001", 2, 10, "accepted", 1, `{"inputTokens":100,"cachedInputTokens":40,"outputTokens":10}`, 2*time.Second)
	asked("00000000-0000-4000-8000-00000000d002", 2, 20, "fallback", 0, `{}`, 4*time.Second)
	asked("00000000-0000-4000-8000-00000000d003", 1, 10, "fallback", 0, `{"inputTokens":999}`, 0)
	// A retry reuses earlier plans as accepted: a reused fallback keeps its source and
	// still counts as a fallback; a reused model plan is marked retry_reuse and does not.
	reused := `INSERT INTO battle_decisions(id,battle_id,attempt,faction_id,target_tick,status,controller_type,prompt_version,tool_schema_version,
			observation,observation_hash,resolved_plan,fallback_source,created_at,resolved_at)
		VALUES($1,$2,2,$3,$4,'accepted','model','v','v','{}','h','{}',$5,$6,$6)`
	exec(t, db, reused, "00000000-0000-4000-8000-00000000d004", recentBattle, factionA, 30, "scripted_fallback", created)
	exec(t, db, reused, "00000000-0000-4000-8000-00000000d005", recentBattle, factionA, 40, "retry_reuse", created)
	exec(t, db, `INSERT INTO leagues(id,owner_id,name,request_digest,battle_salt,scenario_ids,requested_ticks,group_count) VALUES($1,'admin','Cup','d',repeat('a',32),'{frontier-siege}',500,2)`, leagueID)
	exec(
		t,
		db,
		`INSERT INTO league_entrants(league_id,entrant_index,group_index,faction_id,faction_name,controller) VALUES($1,0,0,$2,'Amber','{}'),($1,1,0,$3,'Basalt','{}')`,
		leagueID,
		factionA,
		factionB,
	)
	exec(t, db, `INSERT INTO league_fixtures(id,league_id,sequence,stage,group_index,round,tie,home_entrant,away_entrant,scenario_id,status,attempts,battle_id)
		VALUES('00000000-0000-4000-8000-00000000f001',$1,0,'group',0,1,1,0,1,'frontier-siege','completed',1,$2)`, leagueID, recentBattle)
}

// battleIDs lists the last digit of each selected battle ID, in order.
func battleIDs(t *testing.T, repo *Postgres, filter analyticsservice.Filter, limit int) string {
	t.Helper()
	battles, err := repo.CompletedBattles(context.Background(), filter, limit)
	if err != nil {
		t.Fatal(err)
	}
	result := ""
	for _, b := range battles {
		result += b.ID[len(b.ID)-1:]
	}
	return result
}

func TestCompletedBattleFiltersAgainstPostgres(t *testing.T) {
	db := privateDatabase(t)
	seed(t, db)
	repo := NewPostgres(postgrestest.As(t, db, "battlefield_api"))
	since := time.Now().Add(-120 * time.Hour)
	for name, test := range map[string]struct {
		filter analyticsservice.Filter
		limit  int
		want   string
	}{
		"all, newest first": {analyticsservice.Filter{}, 10, "12"},
		"limit":             {analyticsservice.Filter{}, 1, "1"},
		"rules version":     {analyticsservice.Filter{RulesVersion: "8"}, 10, "2"},
		"unknown version":   {analyticsservice.Filter{RulesVersion: "none"}, 10, ""},
		"since":             {analyticsservice.Filter{Since: &since}, 10, "1"},
		"league":            {analyticsservice.Filter{LeagueID: leagueID}, 10, "1"},
		"other league":      {analyticsservice.Filter{LeagueID: factionA}, 10, ""},
	} {
		if got := battleIDs(t, repo, test.filter, test.limit); got != test.want {
			t.Errorf("%s: battles %q, want %q", name, got, test.want)
		}
	}
}

func TestCompletedBattleDecodingAgainstPostgres(t *testing.T) {
	db := privateDatabase(t)
	seed(t, db)
	battles, err := NewPostgres(postgrestest.As(t, db, "battlefield_api")).CompletedBattles(context.Background(), analyticsservice.Filter{RulesVersion: "9"}, 10)
	if err != nil || len(battles) != 1 {
		t.Fatalf("battles = %+v, %v", battles, err)
	}
	b := battles[0]
	home, away := b.Sides[0], b.Sides[1]
	if b.RulesVersion != "9" || b.Reason != "castle_destroyed" || b.TicksRun != 120 || *b.WinnerFactionID != factionA || home.FactionName != "Amber" || home.Controller.ModelIdentifier != "sonnet" ||
		away.Controller.Type != "scripted" {
		t.Fatalf("battle = %+v", b)
	}
	if home.Stats == nil || home.Stats.CastleHealth != 80 || len(home.Stats.UnitTypes) != 1 || away.Stats == nil {
		t.Fatalf("stats = %+v / %+v", home.Stats, away.Stats)
	}
	// Totals come from attempt 2 only; the attempt-1 decision is ignored. The fallback and
	// the reused fallback count; the reused model plan does not.
	d := home.Decisions
	if d.Model != 4 || d.Fallbacks != 2 || d.InvalidPlans != 1 || d.Resolved != 4 || d.InputTokens != 100 || d.CachedInputTokens != 40 || d.OutputTokens != 10 || d.LatencyMS < 5999 ||
		d.LatencyMS > 6001 {
		t.Fatalf("decisions = %+v", d)
	}
	if away.Decisions != (analytics.Decisions{}) {
		t.Fatalf("scripted side decisions = %+v", away.Decisions)
	}
}
func TestEloResultsAgainstPostgres(t *testing.T) {
	db := privateDatabase(t)
	seed(t, db)
	repo := NewPostgres(postgrestest.As(t, db, "battlefield_api"))
	read := func(f analyticsservice.Filter, id string) []analytics.EloResult {
		var rows []analytics.EloResult
		err := repo.WalkElo(context.Background(), f, id, func(result analytics.EloResult) { rows = append(rows, result) })
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	all := analyticsservice.Filter{}
	rows := read(all, "")
	if len(rows) != 2 || rows[0].ID != olderBattle || rows[0].Fallback || !rows[1].Fallback || rows[0].Score != 1 || rows[0].Controllers[0].ReasoningEffort != "low" ||
		rows[0].Controllers[1].Type != "scripted" {
		t.Fatalf("history %+v", rows)
	}
	if got := read(analyticsservice.Filter{MatchBattleRules: true}, recentBattle); len(got) != 1 || got[0].RulesVersion != "9" {
		t.Fatalf("battle rules %+v", got)
	}
	if got := read(all, olderBattle); len(got) != 1 || got[0].ID != olderBattle {
		t.Fatalf("cutoff %+v", got)
	}
	// A retried battle asks no model again for what it reuses, so only the source tells.
	exec(t, db, `DELETE FROM agent_tasks USING battle_decisions d WHERE d.id=agent_tasks.id AND d.status='fallback' AND d.attempt=2`)
	exec(t, db, `UPDATE battle_decisions SET status='accepted' WHERE status='fallback' AND attempt=2`)
	if got := read(analyticsservice.Filter{LeagueID: leagueID}, ""); len(got) != 1 || !got[0].Fallback {
		t.Fatalf("reused fallback %+v", got)
	}
	exec(t, db, `UPDATE battle_decisions SET fallback_source='retry_reuse' WHERE fallback_source='scripted_fallback'`)
	exec(t, db, `UPDATE battle_runs SET completed_at=(SELECT completed_at FROM battle_runs WHERE id=$1),result='{"winnerFactionId":null}' WHERE id=$2`, recentBattle, olderBattle)
	rows = read(all, "")
	if len(rows) != 2 || rows[0].ID != recentBattle || rows[0].Fallback || rows[1].Score != 0.5 {
		t.Fatalf("tied timestamps, retry and draw %+v", rows)
	}
	exec(t, db, `UPDATE battle_runs SET result=jsonb_build_object('winnerFactionId',$1::text) WHERE id=$2`, factionB, recentBattle)
	if got := read(all, recentBattle); len(got) != 1 || got[0].Score != 0 {
		t.Fatalf("second side win and tie cutoff %+v", got)
	}
}
