// Checks what the time limits of a pool's connections end, and that they stay with the pool.

package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/sqlstate"
)

func TestStatementTimeoutCancelsASleepingQueryAndKeepsTheConnection(t *testing.T) {
	// Without a lifetime, the pool replaces its connection after every use.
	pool, err := Connect(t.Context(), testDatabaseURL(t), Options{MaxConnections: 1, MaxConnectionLifetime: time.Hour, StatementTimeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var before, after int
	if err := pool.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&before); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	_, err = pool.Exec(t.Context(), "SELECT pg_sleep(30)")
	if !sqlstate.StatementCancelled(err) {
		t.Fatalf("sleeping query = %v, want a cancelled statement", err)
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("the query was cancelled after %s", elapsed)
	}
	if err := pool.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&after); err != nil || after != before {
		t.Fatalf("connection after the cancelled statement = %d (%v), want %d again", after, err, before)
	}
}

// testDeadline ends a wait for a lock that would never end if a limit had no effect.
func testDeadline(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// Waiting for a lock counts as part of the statement, so no separate lock limit is needed.
func TestStatementTimeoutCoversLockWaits(t *testing.T) {
	ctx := testDeadline(t)
	pool, err := Connect(ctx, testDatabaseURL(t), Options{MaxConnections: 2, StatementTimeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	holder, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(t.Context())
	key := time.Now().UnixNano()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", key); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", key); !sqlstate.StatementCancelled(err) {
		t.Fatalf("waiting for a held lock = %v, want a cancelled statement", err)
	}
}

func TestIdleInTransactionTimeoutReleasesLocks(t *testing.T) {
	ctx := testDeadline(t)
	pool, err := Connect(ctx, testDatabaseURL(t), Options{MaxConnections: 2, IdleInTransactionTimeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	forgotten, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer forgotten.Rollback(t.Context())
	key := time.Now().UnixNano()
	if _, err := forgotten.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", key); err != nil {
		t.Fatal(err)
	}
	// This waits until PostgreSQL has ended the transaction that holds the lock.
	if _, err := pool.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", key); err != nil {
		t.Fatalf("lock after the idle transaction ended: %v", err)
	}
	if err := forgotten.Commit(ctx); err == nil {
		t.Fatal("the idle transaction could still commit")
	}
}

// pg_dump, psql and the migrations sign in to the same database without the pool.
func TestTimeLimitsDoNotReachOtherConnections(t *testing.T) {
	url := testDatabaseURL(t)
	pool, err := Connect(t.Context(), url, Options{MaxConnections: 1, StatementTimeout: time.Second, IdleInTransactionTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	other, err := pgx.Connect(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close(t.Context())
	for _, setting := range []string{"statement_timeout", "lock_timeout", "idle_in_transaction_session_timeout"} {
		var limit string
		if err := other.QueryRow(t.Context(), "SELECT current_setting($1)", setting).Scan(&limit); err != nil || limit != "0" {
			t.Errorf("%s outside the pool = %q (%v), want no limit", setting, limit, err)
		}
	}
}

// The configured limits replace any in the address, which an operator could have left there.
func TestTimeLimitsOverrideTheAddress(t *testing.T) {
	config, err := parsePoolConfig("postgres://127.0.0.1:1/db?statement_timeout=0", Options{MaxConnections: 1, StatementTimeout: 1500 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if got := config.ConnConfig.RuntimeParams["statement_timeout"]; got != "1500" {
		t.Errorf("statement_timeout = %q, want 1500", got)
	}
	if _, set := config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"]; set {
		t.Error("a limit that is not configured was set")
	}
}
