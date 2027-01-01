// Package postgrestest helps tests use a database as the running services do, and overlap
// transactions without guessing how long something takes.
package postgrestest

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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

// waitersSQL counts the connections that wait for a lock of one process, directly or behind
// another waiter: of several that want the same row, only the first waits for its holder.
const waitersSQL = `
	WITH RECURSIVE waiting(pid) AS (
		SELECT pid FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
		UNION
		SELECT next.pid FROM waiting JOIN pg_stat_activity next ON waiting.pid = ANY(pg_blocking_pids(next.pid))
	)
	SELECT count(*) FROM waiting`

// WaitForWaiters returns once want connections wait for locks that holder's transaction has.
// It looks through db, because holder may be in use, so db needs a free connection. When they
// never do, it reports an error and returns, so that the caller can still end its transaction
// and collect the results.
func WaitForWaiters(t testing.TB, db *pgxpool.Pool, holder pgx.Tx, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	process, waiting := int32(holder.Conn().PgConn().PID()), 0
	for ctx.Err() == nil {
		if err := db.QueryRow(ctx, waitersSQL, process).Scan(&waiting); err != nil {
			t.Errorf("count the connections that wait for a lock: %v", err)
			return
		}
		if waiting == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("%d connections wait for the open transaction, want %d", waiting, want)
}
