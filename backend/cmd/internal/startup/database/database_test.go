// Checks that the pool keeps trying to connect until its context ends and that its
// connections carry the configured time limits.

package database

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/config"
)

func TestConnectStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := Connect(ctx, config.Database{URL: "postgres://battlefield@127.0.0.1:1/battlefield?sslmode=disable", MaxConnections: 1, ConnectTimeout: 10 * time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want the context deadline", err)
	}
}

// The API, the engine and the AI gateway all open their pool here.
func TestConnectLimitsEveryConnection(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	pool, err := Connect(ctx, config.Database{
		URL: url, MaxConnections: 2, MinConnections: 2, MaxConnectionLifetime: time.Minute, ConnectTimeout: 5 * time.Second,
		StatementTimeout: 7 * time.Second, IdleInTransactionTimeout: 45 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for range 2 {
		connection, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer connection.Release()
		for setting, want := range map[string]string{"statement_timeout": "7s", "idle_in_transaction_session_timeout": "45s"} {
			var got string
			if err := connection.QueryRow(ctx, "SELECT current_setting($1)", setting).Scan(&got); err != nil || got != want {
				t.Errorf("%s = %q (%v), want %q", setting, got, err, want)
			}
		}
	}
}
