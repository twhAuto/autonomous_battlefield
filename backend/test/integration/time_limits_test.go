// Checks what players see when PostgreSQL cancels a statement at its time limit: the API
// answers with its error envelope, and a running battle starts again without losing an attempt.

package integration

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/postgrestest"
)

// statementLimit leaves room for ordinary statements on a busy machine.
const statementLimit = time.Second

// limitedComponent connects to the schema of db as one component, with a statement limit.
func limitedComponent(t *testing.T, db *pgxpool.Pool, role string) *pgxpool.Pool {
	t.Helper()
	limited, err := postgres.Connect(t.Context(), db.Config().ConnString(), postgres.Options{
		MaxConnections: 4, MaxConnectionLifetime: time.Minute, StatementTimeout: statementLimit, IdleInTransactionTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(limited.Close)
	return postgrestest.As(t, limited, role)
}

func TestAPIAnswersWhenAQuerySleepsPastItsTimeLimit(t *testing.T) {
	db := isolatedAPIDatabase(t)
	issuer := newAccessIssuer(t)
	api := startIntegrationAPI(t, limitedComponent(t, db, "battlefield_api"), issuer)
	alice := api.as(issuer.user("alice"))
	api.expect(t, alice.get("/v1/factions"), http.StatusOK)

	if _, err := db.Exec(t.Context(), `
		ALTER TABLE factions RENAME TO stored_factions;
		CREATE VIEW factions AS SELECT stored_factions.* FROM pg_sleep(60) LEFT JOIN stored_factions ON true;
		GRANT SELECT ON factions TO battlefield_api`); err != nil {
		t.Fatal(err)
	}
	logs := captureLogs(t)
	started := time.Now()
	response := alice.get("/v1/factions")
	if elapsed := time.Since(started); elapsed < statementLimit/2 || elapsed > 20*time.Second {
		t.Errorf("the API answered after %s, want soon after the limit of %s", elapsed, statementLimit)
	}
	requestID := response.Header.Get("X-Request-ID")
	api.expectError(t, response, http.StatusServiceUnavailable, apierror.CodeUnavailable)
	line := logs.find("faction_list_failed")
	if requestID == "" || !strings.Contains(line, requestID) || !strings.Contains(line, "57014") {
		t.Errorf("log line = %q, want request %q and SQLSTATE 57014", line, requestID)
	}
}

// Another connection holds the battle's row, so the engine can neither save a tick nor hand
// the battle back until the row is free.
func TestEngineReturnsABattleWhoseStatementWasCancelled(t *testing.T) {
	db := isolatedAPIDatabase(t)
	issuer := newAccessIssuer(t)
	api := startIntegrationAPI(t, postgrestest.As(t, db, "battlefield_api"), issuer)
	startIntegrationEngine(t, limitedComponent(t, db, "battlefield_engine"))
	battleID := startBattle(t, api, issuer)

	waitUntil(t, "the battle saves ticks", func() bool {
		var running bool
		err := db.QueryRow(t.Context(), `SELECT status = 'running' AND current_tick > 0 FROM battle_runs WHERE id = $1`, battleID).Scan(&running)
		return err == nil && running
	})
	holdRowUntilStatementsAreCancelled(t, db, battleID)

	var status string
	var attempt, refunded int
	waitUntil(t, "the battle ends", func() bool {
		err := db.QueryRow(t.Context(), `SELECT status, attempt, graceful_requeues FROM battle_runs WHERE id = $1`, battleID).Scan(&status, &attempt, &refunded)
		return err == nil && status != "queued" && status != "running"
	})
	if status != "completed" || attempt < 2 || refunded != attempt-1 {
		t.Fatalf("battle is %s on attempt %d with %d refunded, want it completed on a later attempt and every earlier one refunded", status, attempt, refunded)
	}
}

// startBattle queues a battle of two seconds between two new factions.
func startBattle(t *testing.T, api *integrationAPI, issuer *accessIssuer) string {
	t.Helper()
	alice, bob := api.as(issuer.user("alice")), api.as(issuer.user("bob"))
	blue, red, battleID := randomID(t), randomID(t), randomID(t)
	api.expect(t, alice.post("/v1/factions", factionBody(blue, "Blue")), http.StatusCreated)
	api.expect(t, bob.post("/v1/factions", factionBody(red, "Red")), http.StatusCreated)
	battle := battleBody(battleID, blue, red, 20)
	battle["tickDuration"] = "100ms"
	body, err := json.Marshal(battle)
	if err != nil {
		t.Fatal(err)
	}
	api.expect(t, alice.post("/v1/battles", string(body)), http.StatusAccepted)
	return battleID
}

// holdRowUntilStatementsAreCancelled locks a battle until three statements have waited for it
// one after another. The first two have then reached the limit: a tick, and the first requeue.
func holdRowUntilStatementsAreCancelled(t *testing.T, db *pgxpool.Pool, battleID string) {
	t.Helper()
	holder, err := db.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Rollback(t.Context())
	var process int
	if err := holder.QueryRow(t.Context(), `SELECT pg_backend_pid() FROM battle_runs WHERE id = $1 FOR UPDATE`, battleID).Scan(&process); err != nil {
		t.Fatal(err)
	}
	waited := map[time.Time]bool{}
	waitUntil(t, "three statements wait for the battle", func() bool {
		var started time.Time
		if db.QueryRow(t.Context(), `SELECT query_start FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, process).Scan(&started) == nil {
			waited[started] = true
		}
		return len(waited) == 3
	})
}

func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(45 * time.Second); !done(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited too long until %s", what)
		}
	}
}

// capturedLogs keeps log lines that server goroutines write while the test reads them.
type capturedLogs struct {
	mu    sync.Mutex
	lines bytes.Buffer
}

func captureLogs(t *testing.T) *capturedLogs {
	t.Helper()
	logs := &capturedLogs{}
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(original) })
	return logs
}

func (l *capturedLogs) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines.Write(line)
}

// find returns the first line that contains text, or nothing.
func (l *capturedLogs) find(text string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for line := range strings.Lines(l.lines.String()) {
		if strings.Contains(line, text) {
			return line
		}
	}
	return ""
}
