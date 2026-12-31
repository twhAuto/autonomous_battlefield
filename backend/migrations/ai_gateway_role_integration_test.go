// Checks the AI gateway role migration keeps login-role membership, and that the role ends
// with its rights in every schema, including when the cluster-wide rename already ran.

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
	requireComponentRights(t, db)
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
