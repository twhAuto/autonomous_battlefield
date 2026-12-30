// Checks the AI gateway role migration keeps login-role membership and grants the full
// privilege set in every schema, including when the cluster-wide rename already ran.

package migrations_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3/lock"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

func TestAIGatewayRoleMigrationKeepsMembershipAndGrants(t *testing.T) {
	config := testDatabaseConfig(t)
	admin := stdlib.OpenDB(*config)
	defer admin.Close()
	ctx := context.Background()
	suffix := strings.ReplaceAll(randomUUID(t), "-", "")
	schema, login := "gateway_role_"+suffix, "gateway_login_"+suffix
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatal(err)
	}
	defer execCleanup(ctx, t, admin, `DROP SCHEMA `+schema+` CASCADE`)
	config.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config)
	defer db.Close()
	provider, err := postgres.NewMigrationProvider(db, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(ctx, 16); err != nil {
		t.Fatal(err)
	}
	// Roles are cluster-wide, so another package may already have renamed the role.
	// Hold the migration lock so no rename runs between the check and the grant.
	renamedEarlier := grantLegacyGatewayRole(ctx, t, admin, login)
	defer execCleanup(ctx, t, admin, `DROP ROLE `+login)
	if _, err = provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if !renamedEarlier {
		requireRoleMember(ctx, t, admin, login, "battlefield_ai_gateway")
	}
	requireGatewayRoleGrants(ctx, t, admin, schema)
	if _, err = provider.Up(ctx); err != nil {
		t.Fatal("migration rerun", err)
	}
}

func grantLegacyGatewayRole(ctx context.Context, t *testing.T, admin *sql.DB, login string) bool {
	t.Helper()
	conn, err := admin.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	defer execCleanup(ctx, t, conn, `SELECT pg_advisory_unlock($1)`, lock.DefaultLockID)
	var renamed bool
	if err = conn.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='battlefield_ai_gateway')`).Scan(&renamed); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.ExecContext(ctx, `CREATE ROLE `+login+` LOGIN; GRANT battlefield_mcp TO `+login); err != nil {
		t.Fatal(err)
	}
	return renamed
}

func requireRoleMember(ctx context.Context, t *testing.T, admin *sql.DB, login, role string) {
	t.Helper()
	var member bool
	if err := admin.QueryRowContext(ctx, `SELECT pg_has_role($1, $2, 'MEMBER')`, login, role).Scan(&member); err != nil || !member {
		t.Fatalf("%s is not a member of %s: err=%v", login, role, err)
	}
}

func requireGatewayRoleGrants(ctx context.Context, t *testing.T, admin *sql.DB, schema string) {
	t.Helper()
	var canLogin bool
	if err := admin.QueryRowContext(ctx, `SELECT rolcanlogin FROM pg_roles WHERE rolname='battlefield_ai_gateway'`).Scan(&canLogin); err != nil || canLogin {
		t.Fatalf("gateway role must exist as NOLOGIN: canLogin=%v err=%v", canLogin, err)
	}
	for _, grant := range []struct{ table, privilege string }{
		{"battle_decisions", "SELECT"}, {"battle_controller_evaluation", "SELECT"},
		{"faction_background_generations", "SELECT"}, {"agent_tasks", "SELECT"},
		{"agent_execution_leases", "DELETE"},
	} {
		var granted bool
		if err := admin.QueryRowContext(ctx, `SELECT has_table_privilege('battlefield_ai_gateway', $1, $2)`, schema+"."+grant.table, grant.privilege).Scan(&granted); err != nil || !granted {
			t.Fatalf("gateway role lacks %s on %s: err=%v", grant.privilege, grant.table, err)
		}
	}
	// The gateway records runs. It can neither create tasks nor change what one asks for, and it
	// changes nothing of the game's.
	for _, denied := range []struct{ check, object, privilege string }{
		{"has_table_privilege", "agent_tasks", "INSERT"}, {"has_table_privilege", "agent_tasks", "DELETE"},
		{"has_column_privilege", "agent_tasks', 'profile_id", "UPDATE"}, {"has_column_privilege", "agent_tasks', 'run_limit", "UPDATE"},
		{"has_any_column_privilege", "faction_background_generations", "UPDATE"},
		{"has_any_column_privilege", "battle_decisions", "INSERT"}, {"has_any_column_privilege", "battle_decisions", "UPDATE"},
		{"has_any_column_privilege", "battle_runs", "SELECT"}, {"has_any_column_privilege", "battle_runs", "UPDATE"},
	} {
		var granted bool
		query := `SELECT ` + denied.check + `('battlefield_ai_gateway', '` + schema + `.` + denied.object + `', $1)`
		if err := admin.QueryRowContext(ctx, query, denied.privilege).Scan(&granted); err != nil || granted {
			t.Fatalf("gateway role has %s on %s: err=%v", denied.privilege, denied.object, err)
		}
	}
	for _, column := range []string{"answer", "context_served_at", "reported_at"} {
		var granted bool
		if err := admin.QueryRowContext(ctx, `SELECT has_column_privilege('battlefield_ai_gateway', $1, $2, 'UPDATE')`, schema+".agent_tasks", column).Scan(&granted); err != nil || !granted {
			t.Fatalf("gateway role cannot record %s of a task: %v", column, err)
		}
	}
}
