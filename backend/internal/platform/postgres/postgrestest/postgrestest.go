// Package postgrestest helps tests use a database as the running services do.
package postgrestest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// As opens connections to the database and schema of db that hold only the rights of role, so
// a query that the component's role does not allow fails in its test and not in production.
// Statements that set up or inspect a test belong on db itself.
func As(t testing.TB, db *pgxpool.Pool, role string) *pgxpool.Pool {
	t.Helper()
	config := db.Config()
	config.ConnConfig.RuntimeParams["role"] = role
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
