// Checks that the agent task migration (00032) moves finished background requests onto
// tasks without losing anything, that its Down brings them back, and that it closes abandoned
// model work but refuses to run while any is open.

package migrations_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

const agentTasksVersion = 32

// schemaBefore returns a private schema at the version before a migration.
func schemaBefore(t *testing.T, version int64) (*sql.DB, *goose.Provider) {
	t.Helper()
	db, _ := privateSchema(t)
	provider, err := postgres.NewMigrationProvider(db, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(context.Background(), version-1); err != nil {
		t.Fatal(err)
	}
	return db, provider
}

func dbExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatal(query, err)
	}
}

// rowsAsJSON returns the query's rows as sorted JSON objects, whose keys PostgreSQL orders.
func rowsAsJSON(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT to_jsonb(r)::text FROM (`+query+`) r`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			t.Fatal(err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(values)
	return values
}

func TestAgentTasksMigrationMovesBackgroundsAndBack(t *testing.T) {
	db, provider := schemaBefore(t, agentTasksVersion)
	ctx := context.Background()
	dbExec(t, db, `INSERT INTO faction_generation_accounts(actor_id) VALUES('writer')`)
	for n, outcome := range []struct{ status, background, category, started string }{
		{"succeeded", "Old roots", "", "now() - interval '1 minute'"},
		{"failed", "", "invalid_output", "now() - interval '1 minute'"},
		{"expired", "", "queue_timeout", "NULL"},
	} {
		dbExec(t, db, `INSERT INTO faction_background_generations(id,actor_id,idempotency_key,input_hash,input,profile_id,model_label,prompt_version,status,
			background,error_category,created_at,started_at,finished_at,expires_at,execution_seconds,worker_id,usage,metadata,submissions,runtime)
			VALUES($1,'writer',$2,'hash','{"name":"Northwind"}','profile','Writer','v2',$3,$4,$5,now()-interval '2 minutes',`+outcome.started+`,now(),
			now()+interval '1 minute',120,'worker','{"requests":2}','{"runtime":"cli"}',$6,'api')`,
			randomUUID(t), fmt.Sprint(n), outcome.status, outcome.background, outcome.category, n)
	}
	const all, usage = `SELECT * FROM faction_background_generations`, `SELECT * FROM friend_ai_usage`
	before, usageBefore := rowsAsJSON(t, db, all), rowsAsJSON(t, db, usage)

	if _, err := provider.UpTo(ctx, agentTasksVersion); err != nil {
		t.Fatal(err)
	}
	moved := rowsAsJSON(t, db, `SELECT t.type, t.owner_id, t.status, t.answer, t.error_category, t.usage, t.claimed_at IS NOT NULL AS ran
		FROM agent_tasks t JOIN faction_background_generations g ON g.id = t.id AND g.created_at = t.created_at`)
	want := []string{
		`{"ran": false, "type": "faction_background", "usage": {"requests": 2}, "answer": null, "status": "failed", "owner_id": "writer", "error_category": "queue_timeout"}`,
		`{"ran": true, "type": "faction_background", "usage": {"requests": 2}, "answer": null, "status": "failed", "owner_id": "writer", "error_category": "invalid_output"}`,
		`{"ran": true, "type": "faction_background", "usage": {"requests": 2}, "answer": {"background": "Old roots"}, "status": "succeeded", "owner_id": "writer", "error_category": ""}`,
	}
	if !slices.Equal(moved, want) {
		t.Fatalf("tasks:\n%s\nwant:\n%s", strings.Join(moved, "\n"), strings.Join(want, "\n"))
	}
	if got := rowsAsJSON(t, db, usage); !slices.Equal(got, usageBefore) {
		t.Fatalf("usage changed:\n%v\nwant:\n%v", got, usageBefore)
	}

	if _, err := provider.DownTo(ctx, agentTasksVersion-1); err != nil {
		t.Fatal(err)
	}
	if got := rowsAsJSON(t, db, all); !slices.Equal(got, before) {
		t.Fatalf("the way back changed the requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(before, "\n"))
	}
	if got := rowsAsJSON(t, db, usage); !slices.Equal(got, usageBefore) {
		t.Fatalf("the way back changed the usage:\n%v\nwant:\n%v", got, usageBefore)
	}
}

// These statements add a battle with a status, one of its decisions with a status and a
// lease, and a background request with a status and an expiry.
const (
	battleRow = `INSERT INTO battle_runs(id,scenario_id,scenario_digest,scenario_snapshot,requested_ticks,initial_state,current_state,status)
		VALUES('00000000-0000-4000-8000-000000000001','s','d','{}',10,'{}','{}',%s)`
	decisionRow = `INSERT INTO battle_decisions(id,battle_id,attempt,faction_id,target_tick,controller_type,runtime,
		prompt_version,tool_schema_version,observation,observation_hash,status,lease_owner,lease_expires_at)
		VALUES(gen_random_uuid(),'00000000-0000-4000-8000-000000000001',1,gen_random_uuid(),1,'model','cli','v','v','{}','h',%s)`
	writerRow     = `INSERT INTO faction_generation_accounts(actor_id) VALUES('writer')`
	backgroundRow = `INSERT INTO faction_background_generations(id,actor_id,idempotency_key,input_hash,input,profile_id,model_label,prompt_version,
		execution_seconds,status,expires_at) VALUES(gen_random_uuid(),'writer','k','h','{}','p','m','v',120,%s)`
)

// A crash can leave work open that nothing will ever finish. It must not block the migration.
func TestAgentTasksMigrationClosesAbandonedWork(t *testing.T) {
	db, provider := schemaBefore(t, agentTasksVersion)
	dbExec(t, db, fmt.Sprintf(battleRow, `'completed'`))
	dbExec(t, db, fmt.Sprintf(decisionRow, `'pending',NULL,NULL`))
	dbExec(t, db, fmt.Sprintf(decisionRow, `'running','worker',now()-interval '1 second'`))
	dbExec(t, db, fmt.Sprintf(decisionRow, `'accepted',NULL,NULL`))
	dbExec(t, db, writerRow)
	dbExec(t, db, fmt.Sprintf(backgroundRow, `'queued',now()-interval '1 second'`))
	if _, err := provider.UpTo(context.Background(), agentTasksVersion); err != nil {
		t.Fatal(err)
	}
	const closed = `{"status": "failed", "resolved": true, "error_category": "battle_stopped"}`
	if got, want := rowsAsJSON(t, db, `SELECT status, error_category, resolved_at IS NOT NULL AS resolved FROM battle_decisions`),
		[]string{`{"status": "accepted", "resolved": false, "error_category": ""}`, closed, closed}; !slices.Equal(got, want) {
		t.Errorf("decisions %v, want %v", got, want)
	}
	if got, want := rowsAsJSON(t, db, `SELECT status, error_category FROM agent_tasks`), []string{`{"status": "failed", "error_category": "queue_timeout"}`}; !slices.Equal(got, want) {
		t.Errorf("tasks %v, want %v", got, want)
	}
}

func TestAgentTasksMigrationRefusesOpenWork(t *testing.T) {
	for name, seed := range map[string][]string{
		"battle":             {fmt.Sprintf(battleRow, `'queued'`)},
		"decision":           {fmt.Sprintf(battleRow, `'stopped'`), fmt.Sprintf(decisionRow, `'running','worker',now()+interval '1 minute'`)},
		"background request": {writerRow, fmt.Sprintf(backgroundRow, `'queued',now()+interval '1 minute'`)},
		"run without its report": {writerRow, fmt.Sprintf(backgroundRow, `'running',now()-interval '1 second'`),
			`INSERT INTO agent_execution_leases(id,expires_at) SELECT id, now() + interval '1 minute' FROM faction_background_generations`},
	} {
		t.Run(name, func(t *testing.T) {
			db, provider := schemaBefore(t, agentTasksVersion)
			for _, statement := range seed {
				dbExec(t, db, statement)
			}
			if _, err := provider.UpTo(context.Background(), agentTasksVersion); err == nil || !strings.Contains(err.Error(), "let open battles, decisions and background requests finish") {
				t.Fatalf("migrated with an open %s: %v", name, err)
			}
			if version, err := provider.GetDBVersion(context.Background()); err != nil || version != agentTasksVersion-1 {
				t.Fatalf("version %d after a refusal: %v", version, err)
			}
		})
	}
}

// Going back would lose tasks that the previous schema has no table for.
func TestAgentTasksMigrationKeepsWhatItCannotMoveBack(t *testing.T) {
	for name, task := range map[string]string{
		"open background": `'faction_background','queued'`,
		"other type":      `'summary','failed'`,
	} {
		t.Run(name, func(t *testing.T) {
			db, provider := schemaBefore(t, agentTasksVersion)
			if _, err := provider.UpTo(context.Background(), agentTasksVersion); err != nil {
				t.Fatal(err)
			}
			dbExec(t, db, `INSERT INTO agent_tasks(id,owner_id,profile_id,runtime,run_seconds,expires_at,type,status)
				VALUES('30000000-0000-4000-8000-000000000001','writer','p','api',60,now()+interval '1 minute',`+task+`)`)
			if _, err := provider.DownTo(context.Background(), agentTasksVersion-1); err == nil {
				t.Fatal("went back and lost the task")
			}
			if left := rowsAsJSON(t, db, `SELECT id FROM agent_tasks`); len(left) != 1 {
				t.Fatalf("tasks after a refusal: %v", left)
			}
		})
	}
}
