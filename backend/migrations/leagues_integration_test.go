// Checks migration 00022: the downgrade refuses to strand a running league.

package migrations_test

import (
	"context"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/migrations"
)

func TestLeagueDowngradeRefusesRunningLeagues(t *testing.T) {
	db, _ := privateSchema(t)
	ctx := context.Background()
	provider, err := postgres.NewMigrationProvider(db, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	league := randomUUID(t)
	if _, err = db.ExecContext(
		ctx,
		`INSERT INTO leagues(id,owner_id,name,request_digest,battle_salt,scenario_ids,requested_ticks,group_count) VALUES($1,'admin','Cup','d',repeat('a',32),'{frontier-siege}',500,2)`,
		league,
	); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Down(ctx); err == nil {
		t.Fatal("downgrade dropped a running league")
	}
	if _, err = db.ExecContext(ctx, `UPDATE leagues SET status='cancelled', completed_at=now() WHERE id=$1`, league); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.Down(ctx); err != nil {
		t.Fatalf("downgrade with only settled leagues: %v", err)
	}
}
