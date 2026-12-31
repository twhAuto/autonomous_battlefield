// Checks what the role of each component may do with every table and view, and that
// PostgreSQL refuses the rest.

package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/postgrestest"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

const (
	api     = "battlefield_api"
	engine  = "battlefield_engine"
	gateway = "battlefield_ai_gateway"

	createTask = "INSERT(expires_at finish_by id input model_identifier model_label owner_id priority profile_id prompt_version " +
		"reasoning_effort run_group run_limit run_seconds runtime traceparent tracestate type)"
	closeTask = "UPDATE(error_category finished_at status)"
)

// componentRights holds every table and view of the schema with what each role may do there. A
// migration that adds one fails here until it says who uses it; docs/architecture/database.md
// says the same in words.
var componentRights = map[string]map[string]string{
	"factions":                       {api: "SELECT, INSERT, UPDATE, DELETE"},
	"leagues":                        {api: "SELECT, INSERT, UPDATE"},
	"league_entrants":                {api: "SELECT, INSERT, UPDATE"},
	"league_fixtures":                {api: "SELECT, INSERT, UPDATE"},
	"people":                         {api: "SELECT, INSERT, UPDATE"},
	"player_members":                 {api: "SELECT, INSERT, UPDATE, DELETE"},
	"player_membership_sync":         {api: "SELECT, UPDATE"},
	"player_membership_audit":        {api: "INSERT"},
	"model_access_policy":            {api: "SELECT, UPDATE"},
	"faction_generation_accounts":    {api: "SELECT, INSERT, UPDATE"},
	"faction_background_generations": {api: "SELECT, INSERT", gateway: "SELECT"},
	"battle_runs": {
		api: "SELECT, INSERT(admission_exempt current_state decision_budget_exempt id initial_state owner_id requested_ticks scenario_digest " +
			"scenario_id scenario_snapshot tester_allowance traceparent tracestate), " +
			"UPDATE(completed_at lease_expires_at lease_owner paused status updated_at)",
		engine: "SELECT, UPDATE(attempt completed_at current_state current_tick error_code error_message graceful_requeues " +
			"lease_expires_at lease_owner paused result started_at status updated_at)",
	},
	"battle_events":        {api: "SELECT", engine: "SELECT, INSERT"},
	"battle_replay_frames": {api: "SELECT", engine: "SELECT, INSERT"},
	"battle_decisions":     {api: "SELECT", engine: "SELECT, INSERT, UPDATE", gateway: "SELECT"},
	"agent_tasks": {
		api:    "SELECT, " + createTask + ", " + closeTask,
		engine: "SELECT, " + createTask + ", " + closeTask,
		gateway: "SELECT, UPDATE(answer claimed_at context_served_at error_category expires_at finished_at invalid_answers " +
			"metadata model_label reported_at status usage worker_id)",
	},
	"agent_execution_leases":       {gateway: "SELECT, INSERT, UPDATE, DELETE"},
	"runtime_policy":               {api: "SELECT, UPDATE(id)", engine: "SELECT", gateway: "SELECT, UPDATE(id)"},
	"battle_controller_evaluation": {gateway: "SELECT"},
	"friend_ai_usage":              {},
	"goose_db_version":             {},
}

func TestComponentRolesHoldExactlyTheirRights(t *testing.T) {
	requireComponentRights(t, stdlib.OpenDBFromPool(migratedSchema(t)))
}

// requireComponentRights compares the rights in the schema of db with componentRights.
func requireComponentRights(t *testing.T, db *sql.DB) {
	t.Helper()
	held := heldRights(t, db)
	for object, roles := range held {
		want, known := componentRights[object]
		if !known {
			t.Errorf("no component is named for %s: grant its rights in the migration and add it to componentRights", object)
			continue
		}
		for role, rights := range roles {
			if rights != want[role] {
				t.Errorf("%s on %s\nholds %q\nwant  %q", role, object, rights, want[role])
			}
		}
	}
	for object := range componentRights {
		if held[object] == nil {
			t.Errorf("componentRights names %s, which does not exist", object)
		}
	}
	for _, role := range []string{api, engine, gateway} {
		var limited bool
		if err := db.QueryRowContext(t.Context(), `SELECT NOT (rolcanlogin OR rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls)
				AND has_schema_privilege(oid, current_schema(), 'USAGE') AND NOT has_schema_privilege(oid, current_schema(), 'CREATE')
				AND NOT EXISTS (SELECT 1 FROM pg_auth_members WHERE member = pg_roles.oid)
			FROM pg_roles WHERE rolname = $1`, role).Scan(&limited); err != nil || !limited {
			t.Errorf("%s must use the schema without a login, a right to change it, or another role's rights: %v", role, err)
		}
	}
}

// heldRights returns the rights of each role on each table and view. A right on some columns
// only is followed by their names.
func heldRights(t *testing.T, db *sql.DB) map[string]map[string]string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `
		SELECT object.relname, role.rolname, COALESCE(string_agg(
			CASE WHEN has_table_privilege(role.oid, object.oid, privilege) THEN privilege
				WHEN position <= 4 THEN (
					SELECT privilege || '(' || string_agg(attname, ' ' ORDER BY attname) || ')'
					FROM pg_attribute WHERE attrelid = object.oid AND attnum > 0 AND NOT attisdropped AND has_column_privilege(role.oid, object.oid, attnum, privilege))
			END, ', ' ORDER BY position), '')
		FROM pg_class object CROSS JOIN pg_roles role
		CROSS JOIN unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'REFERENCES', 'DELETE', 'TRUNCATE', 'TRIGGER'] ||
			CASE WHEN current_setting('server_version_num')::integer >= 170000 THEN ARRAY['MAINTAIN'] ELSE '{}' END) WITH ORDINALITY AS known(privilege, position)
		WHERE object.relnamespace = current_schema()::regnamespace AND object.relkind IN ('r', 'p', 'v', 'm', 'f') AND role.rolname IN ($1, $2, $3)
		GROUP BY object.relname, role.rolname`, api, engine, gateway)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	held := map[string]map[string]string{}
	for rows.Next() {
		var object, role, rights string
		if err := rows.Scan(&object, &role, &rights); err != nil {
			t.Fatal(err)
		}
		if held[object] == nil {
			held[object] = map[string]string{}
		}
		held[object][role] = rights
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return held
}

func TestComponentsAreRefusedTheWorkOfOthers(t *testing.T) {
	db := migratedSchema(t)
	for role, statements := range map[string][]string{
		api: {
			`INSERT INTO battle_events (battle_id, attempt, sequence, tick, type, payload) VALUES (gen_random_uuid(), 1, 1, 1, 'unit_destroyed', '{}')`,
			`INSERT INTO battle_runs (id, status, result) VALUES (gen_random_uuid(), 'completed', '{}')`,
			`UPDATE battle_runs SET result = '{}'`,
			`UPDATE battle_decisions SET resolved_plan = '{}'`,
			`UPDATE agent_tasks SET answer = '{}'`,
			`DELETE FROM battle_runs`,
			`SELECT * FROM player_membership_audit`,
			`DELETE FROM agent_execution_leases`,
			`UPDATE runtime_policy SET ai_enabled = true`,
			`CREATE TABLE extra (id integer)`,
		},
		engine: {
			`SELECT email FROM player_members`,
			`SELECT display_name FROM people`,
			`UPDATE factions SET doctrine = ''`,
			`UPDATE leagues SET status = 'cancelled'`,
			`UPDATE battle_runs SET owner_id = ''`,
			`INSERT INTO battle_runs (id) VALUES (gen_random_uuid())`,
			`DELETE FROM battle_events`,
			`UPDATE agent_tasks SET answer = '{}'`,
			`CREATE TABLE extra (id integer)`,
		},
		gateway: {
			`SELECT * FROM battle_runs`,
			`SELECT email FROM player_members`,
			`UPDATE battle_decisions SET resolved_plan = '{}'`,
			`UPDATE agent_tasks SET profile_id = ''`,
			`INSERT INTO agent_tasks (id) VALUES (gen_random_uuid())`,
			`CREATE TABLE extra (id integer)`,
		},
	} {
		component := postgrestest.As(t, db, role)
		for _, statement := range statements {
			_, err := component.Exec(t.Context(), statement)
			var refused *pgconn.PgError
			if !errors.As(err, &refused) || refused.Code != "42501" {
				t.Errorf("%s ran %s: %v", role, statement, err)
			}
		}
	}
}

func TestComponentRolesMigrationDownTakesTheRightsBack(t *testing.T) {
	db, _ := privateSchema(t)
	provider, err := postgres.NewMigrationProvider(db, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(context.Background(), 34); err != nil {
		t.Fatal(err)
	}
	before := heldRights(t, db)
	if _, err := provider.DownTo(context.Background(), 33); err != nil {
		t.Fatal(err)
	}
	for object, roles := range heldRights(t, db) {
		if roles[api] != "" || roles[engine] != "" {
			t.Errorf("%s: the API still holds %q and the engine %q", object, roles[api], roles[engine])
		}
		if roles[gateway] != before[object][gateway] {
			t.Errorf("%s: the gateway holds %q, and held %q before", object, roles[gateway], before[object][gateway])
		}
	}
	if _, err := provider.UpTo(context.Background(), 34); err != nil {
		t.Fatal("migration rerun", err)
	}
}
