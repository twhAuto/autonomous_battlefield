// Checks battle snapshot persistence, decoding, control transitions, events, and queue
// error mapping with database doubles.

package repo

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	battleservice "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/service"
	battle "github.com/twhAuto/autonomous_battlefield/backend/internal/game"
)

var errDatabase = errors.New("database unavailable")

func TestCreateBattlePersistsSnapshotAndMapsErrors(t *testing.T) {
	params := battleservice.CreateBattleParams{
		ID: "battle-1", ScenarioID: "scenario-1", ScenarioDigest: "digest",
		ScenarioSnapshot: battle.Scenario{ID: "scenario-1"}, RequestedTicks: 25, AdmissionExempt: true, DecisionBudgetExempt: true,
	}

	t.Run("success", func(t *testing.T) {
		db := &battleDB{execTag: pgconn.NewCommandTag("INSERT 0 1")}
		if err := NewPostgres(db).CreateBattle(context.Background(), params); err != nil {
			t.Fatalf("CreateBattle() returned an error: %v", err)
		}
		if len(db.execArgs) != 12 || db.execArgs[0] != params.ID || db.execArgs[4] != params.RequestedTicks || db.execArgs[9] != true || db.execArgs[10] != false || db.execArgs[11] != true {
			t.Fatalf("Exec arguments = %#v", db.execArgs)
		}
		var stored battle.Scenario
		if err := json.Unmarshal(db.execArgs[3].([]byte), &stored); err != nil || stored.ID != params.ScenarioID {
			t.Fatalf("stored scenario = %#v, error = %v", stored, err)
		}
	})

	for _, test := range []struct {
		name string
		err  error
		want error
	}{
		{name: "duplicate", err: &pgconn.PgError{Code: "23505"}, want: battleservice.ErrBattleAlreadyExists},
		{name: "database error", err: errDatabase, want: errDatabase},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := NewPostgres(&battleDB{execErr: test.err}).CreateBattle(context.Background(), params)
			if !errors.Is(err, test.want) {
				t.Fatalf("CreateBattle() error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestGetBattleDecodesStoredRun(t *testing.T) {
	now := time.Now().UTC()
	started := now.Add(time.Second)
	completed := now.Add(2 * time.Second)
	errorCode := "none"
	errorMessage := ""
	winner := "northwind"
	scenario := battle.Scenario{ID: "scenario-1", RulesVersion: "1"}
	result := battle.Result{WinnerFactionID: &winner, Reason: "elimination", TicksRun: 4}
	scenarioJSON, _ := json.Marshal(scenario)
	resultJSON, _ := json.Marshal(result)
	stateJSON, _ := json.Marshal(battle.State{BattleID: "battle-1", Tick: 4})
	leagueID, leagueName, fixtureID, stage, round, tie := "league-1", "Cup", "fixture-1", "semifinal", 1, 2
	db := &battleDB{row: battleRow(func(destinations ...any) error {
		values := []any{
			"battle-1", "scenario-1", "digest", scenarioJSON, uint64(10), stateJSON, stateJSON, uint64(4),
			"completed", false, 2, resultJSON, &errorCode, &errorMessage, now, &started, &completed, "legacy-admin",
			&leagueID, &leagueName, &fixtureID, &stage, (*int)(nil), &round, &tie,
		}
		return assignBattleValues(destinations, values)
	})}

	run, err := NewPostgres(db).GetBattle(context.Background(), "battle-1")
	if err != nil {
		t.Fatalf("GetBattle() returned an error: %v", err)
	}
	if run.ID != "battle-1" || run.ScenarioSnapshot.ID != scenario.ID || run.Result == nil || run.Result.Reason != result.Reason {
		t.Fatalf("GetBattle() = %#v", run)
	}
	if run.League == nil || run.League.Name != "Cup" || run.League.Stage != "semifinal" || run.League.Tie != 2 || run.League.Group != nil {
		t.Fatalf("GetBattle() league = %#v", run.League)
	}
}

func TestGetBattleMapsReadAndDecodeErrors(t *testing.T) {
	tests := []struct {
		name string
		row  pgx.Row
		want error
	}{
		{name: "not found", row: battleRow(func(...any) error { return pgx.ErrNoRows }), want: battleservice.ErrBattleNotFound},
		{name: "query", row: battleRow(func(...any) error { return errDatabase }), want: errDatabase},
		{name: "scenario JSON", row: storedBattleRow([]byte("{"), nil), want: errors.New("decode battle")},
		{name: "result JSON", row: storedBattleRow([]byte(`{"id":"scenario-1"}`), []byte("{")), want: errors.New("decode battle")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewPostgres(&battleDB{row: test.row}).GetBattle(context.Background(), "battle-1")
			if test.want == errDatabase || test.want == battleservice.ErrBattleNotFound {
				if !errors.Is(err, test.want) {
					t.Fatalf("GetBattle() error = %v, want %v", err, test.want)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want.Error()) {
				t.Fatalf("GetBattle() error = %v, want text %q", err, test.want)
			}
		})
	}
}

func TestStopBattleMapsStateAndDatabaseResults(t *testing.T) {
	stopRow := func(stopped, previous string) pgx.Row {
		return battleRow(func(destinations ...any) error {
			return assignBattleValues(destinations, []any{stopped, previous})
		})
	}
	for _, test := range []struct {
		name string
		row  pgx.Row
		want error
	}{
		{name: "running", row: stopRow("stopped", "running")},
		{name: "queued", row: stopRow("stopped", "queued")},
		{name: "missing", row: stopRow("", ""), want: battleservice.ErrBattleNotFound},
		{name: "settled", row: stopRow("", "completed"), want: battleservice.ErrBattleNotActive},
		{name: "failed", row: stopRow("", "failed"), want: battleservice.ErrBattleNotActive},
		{name: "already stopped retry", row: stopRow("", "stopped")},
		{name: "database", row: battleRow(func(...any) error { return errDatabase }), want: errDatabase},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := &battleDB{row: test.row}
			err := NewPostgres(db).StopBattle(context.Background(), "battle-1")
			if test.want == nil && err != nil {
				t.Fatal(err)
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if test.name == "running" && (!strings.Contains(db.queryRowSQL, "status = 'stopped'") || db.committed != 1) {
				t.Fatalf("stop SQL does not settle the run (%d commits): %s", db.committed, db.queryRowSQL)
			}
		})
	}
}

func TestSetBattlePausedMapsStateAndDatabaseResults(t *testing.T) {
	statusRow := func(status string) pgx.Row {
		return battleRow(func(destinations ...any) error { return assignBattleValues(destinations, []any{status}) })
	}
	for _, test := range []struct {
		name string
		row  pgx.Row
		want error
	}{
		{name: "running", row: statusRow("running")},
		{name: "queued", row: statusRow("queued")},
		{name: "missing", row: statusRow(""), want: battleservice.ErrBattleNotFound},
		{name: "settled", row: statusRow("completed"), want: battleservice.ErrBattleNotActive},
		{name: "database", row: battleRow(func(...any) error { return errDatabase }), want: errDatabase},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := &battleDB{row: test.row}
			err := NewPostgres(db).SetBattlePaused(context.Background(), "battle-1", true)
			if test.want == nil && err != nil {
				t.Fatal(err)
			}
			if test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if test.name == "running" && !strings.Contains(db.queryRowSQL, "SET paused = $2") {
				t.Fatalf("pause SQL = %s", db.queryRowSQL)
			}
		})
	}
}

func TestBattlePausedRequiresOwnedLease(t *testing.T) {
	lease := queue.Lease{BattleID: "battle-1", Attempt: 2, Owner: "worker-1"}
	paused, err := NewPostgres(&battleDB{row: booleanBattleRow(true)}).BattlePaused(context.Background(), lease)
	if err != nil || !paused {
		t.Fatalf("BattlePaused() = %t, %v", paused, err)
	}
	if _, err := NewPostgres(&battleDB{row: battleRow(func(...any) error { return pgx.ErrNoRows })}).BattlePaused(context.Background(), lease); !errors.Is(err, queue.ErrLeaseLost) {
		t.Fatalf("missing lease error = %v", err)
	}
}

func TestBattleStoppedReportsDatabaseErrors(t *testing.T) {
	failing := battleRow(func(...any) error { return errDatabase })
	if stopped, err := NewPostgres(&battleDB{row: failing}).BattleStopped(context.Background(), queue.Lease{BattleID: "battle-1", Attempt: 1}); stopped || !errors.Is(err, errDatabase) {
		t.Fatalf("BattleStopped() = %t, %v, want the database error", stopped, err)
	}
}

func TestListBattleEventsDecodesRowsAndMapsErrors(t *testing.T) {
	now := time.Now().UTC()
	rows := &battleRows{scans: []battleRow{
		func(destinations ...any) error {
			return assignBattleValues(destinations, []any{2, uint64(3), uint64(4), "tick_completed", []byte(`{"damage":7}`), now})
		},
	}}
	events, err := NewPostgres(&battleDB{rows: rows}).ListBattleEvents(context.Background(), "battle-1", 2, 1, 50, false)
	if err != nil {
		t.Fatalf("ListBattleEvents() returned an error: %v", err)
	}
	want := []battleservice.StoredBattleEvent{{Attempt: 2, Sequence: 3, Tick: 4, Type: "tick_completed", Data: map[string]any{"damage": float64(7)}, CreatedAt: now}}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %#v, want %#v", events, want)
	}

	tests := []struct {
		name string
		db   *battleDB
	}{
		{name: "query", db: &battleDB{queryErr: errDatabase}},
		{name: "scan", db: &battleDB{rows: &battleRows{scans: []battleRow{func(...any) error { return errDatabase }}}}},
		{name: "payload", db: &battleDB{rows: &battleRows{scans: []battleRow{func(destinations ...any) error {
			return assignBattleValues(destinations, []any{1, uint64(1), uint64(1), "event", []byte("{"), now})
		}}}}},
		{name: "iteration", db: &battleDB{rows: &battleRows{iterationErr: errDatabase}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewPostgres(test.db).ListBattleEvents(context.Background(), "battle-1", 1, 0, 50, true); err == nil {
				t.Fatal("ListBattleEvents() returned no error")
			}
		})
	}
}

func TestClaimBattleClaimsAndDecodesJob(t *testing.T) {
	scenario := battle.Scenario{ID: "scenario-1", RulesVersion: "1"}
	snapshot, _ := json.Marshal(scenario)
	db := &battleDB{execTag: pgconn.NewCommandTag("UPDATE 0"), row: battleRow(func(destinations ...any) error {
		return assignBattleValues(destinations, []any{"battle-1", 2, snapshot, uint64(30), "00-test-trace", "test-state"})
	})}

	job, err := NewPostgres(db).ClaimBattle(context.Background(), "worker-1", time.Minute, 3)
	if err != nil {
		t.Fatalf("ClaimBattle() returned an error: %v", err)
	}
	if job.Lease != (queue.Lease{BattleID: "battle-1", Attempt: 2, Owner: "worker-1"}) || job.Scenario.ID != scenario.ID || job.RequestedTicks != 30 {
		t.Fatalf("ClaimBattle() = %#v", job)
	}
}

func TestFailExhaustedBattles(t *testing.T) {
	db := &battleDB{}
	if err := NewPostgres(db).FailExhaustedBattles(context.Background(), 3); err != nil || len(db.execArgs) != 1 || db.execArgs[0] != 3 {
		t.Fatalf("err=%v args=%v", err, db.execArgs)
	}
	if err := NewPostgres(&battleDB{execErr: errDatabase}).FailExhaustedBattles(context.Background(), 3); !errors.Is(err, errDatabase) {
		t.Fatalf("FailExhaustedBattles() error = %v, want %v", err, errDatabase)
	}
}

func TestExpireBattlesPassesTheTimeoutPolicy(t *testing.T) {
	db := &battleDB{}
	if err := NewPostgres(db).ExpireBattles(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(db.queryArgs) != 2 || db.queryArgs[0] != "1h0m0s" || db.queryArgs[1] != battleTimeoutMessage {
		t.Fatalf("args=%v", db.queryArgs)
	}
	if err := NewPostgres(&battleDB{queryErr: errDatabase}).ExpireBattles(context.Background()); !errors.Is(err, errDatabase) {
		t.Fatalf("ExpireBattles() error = %v, want %v", err, errDatabase)
	}
}

func TestClaimBattleMapsQueueErrors(t *testing.T) {
	tests := []struct {
		name string
		db   *battleDB
		want error
	}{
		{name: "empty", db: &battleDB{row: battleRow(func(...any) error { return pgx.ErrNoRows })}, want: queue.ErrNoBattleAvailable},
		{name: "claim", db: &battleDB{row: battleRow(func(...any) error { return errDatabase })}, want: errDatabase},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewPostgres(test.db).ClaimBattle(context.Background(), "worker-1", time.Minute, 3)
			if !errors.Is(err, test.want) {
				t.Fatalf("ClaimBattle() error = %v, want %v", err, test.want)
			}
		})
	}
}

// TestClaimBattleKeepsUndecodableSnapshotClaimed returns the claimed job with its decode
// error, so the worker can fail that battle and keep claiming others.
func TestClaimBattleKeepsUndecodableSnapshotClaimed(t *testing.T) {
	db := &battleDB{row: battleRow(func(destinations ...any) error {
		return assignBattleValues(destinations, []any{"battle-1", 1, []byte("{"), uint64(1), "", ""})
	})}
	job, err := NewPostgres(db).ClaimBattle(context.Background(), "worker-1", time.Minute, 3)
	if err != nil || job == nil || job.Lease != (queue.Lease{BattleID: "battle-1", Attempt: 1, Owner: "worker-1"}) {
		t.Fatalf("ClaimBattle() = %+v, %v", job, err)
	}
	if job.ScenarioError == nil || !strings.Contains(job.ScenarioError.Error(), `decode claimed battle "battle-1" scenario`) {
		t.Fatalf("scenario error = %v", job.ScenarioError)
	}
}

func TestLeaseMutations(t *testing.T) {
	lease := queue.Lease{BattleID: "battle-1", Attempt: 2, Owner: "worker-1"}
	transition := battle.Transition{Tick: 3, Events: []battle.Event{{Sequence: 1, Tick: 3, Type: "tick"}}}

	t.Run("heartbeat", func(t *testing.T) {
		for _, test := range leaseExecCases() {
			t.Run(test.name, func(t *testing.T) {
				err := NewPostgres(test.db()).HeartbeatBattle(context.Background(), lease, time.Minute)
				assertLeaseError(t, err, test.want)
			})
		}
	})

	t.Run("save tick", func(t *testing.T) {
		for _, test := range leaseRowCases() {
			t.Run(test.name, func(t *testing.T) {
				err := NewPostgres(test.db()).SaveTick(context.Background(), lease, transition, time.Minute)
				assertLeaseError(t, err, test.want)
			})
		}
	})

	t.Run("requeue", func(t *testing.T) {
		for _, test := range leaseExecCases() {
			t.Run(test.name, func(t *testing.T) {
				assertLeaseError(t, NewPostgres(test.db()).RequeueBattle(context.Background(), lease), test.want)
			})
		}
	})

	t.Run("complete validates transition", func(t *testing.T) {
		if err := NewPostgres(&battleDB{}).CompleteBattle(context.Background(), lease, transition); err == nil {
			t.Fatal("CompleteBattle() accepted an unfinished transition")
		}
	})

	t.Run("complete", func(t *testing.T) {
		finished := transition
		finished.Finished = true
		finished.Result = &battle.Result{Reason: "tick_limit", TicksRun: transition.Tick}
		for _, test := range leaseRowCases() {
			t.Run(test.name, func(t *testing.T) {
				err := NewPostgres(test.db()).CompleteBattle(context.Background(), lease, finished)
				assertLeaseError(t, err, test.want)
			})
		}
	})

	for _, operation := range []struct {
		name string
		run  func(*Postgres) error
	}{
		{name: "fail", run: func(repository *Postgres) error {
			return repository.FailBattle(context.Background(), lease, "failed", "message")
		}},
	} {
		t.Run(operation.name, func(t *testing.T) {
			for _, test := range leaseExecCases() {
				t.Run(test.name, func(t *testing.T) {
					assertLeaseError(t, operation.run(NewPostgres(test.db())), test.want)
				})
			}
		})
	}
}

type leaseCase struct {
	name string
	db   func() *battleDB
	want error
}

func leaseExecCases() []leaseCase {
	return []leaseCase{
		{name: "success", db: func() *battleDB { return &battleDB{execTag: pgconn.NewCommandTag("UPDATE 1")} }},
		{name: "database error", db: func() *battleDB { return &battleDB{execErr: errDatabase} }, want: errDatabase},
		{name: "lease lost", db: func() *battleDB { return &battleDB{execTag: pgconn.NewCommandTag("UPDATE 0")} }, want: queue.ErrLeaseLost},
	}
}

func leaseRowCases() []leaseCase {
	return []leaseCase{
		{name: "success", db: func() *battleDB { return &battleDB{row: booleanBattleRow(true)} }},
		{name: "database error", db: func() *battleDB { return &battleDB{row: battleRow(func(...any) error { return errDatabase })} }, want: errDatabase},
		{name: "lease lost", db: func() *battleDB { return &battleDB{row: booleanBattleRow(false)} }, want: queue.ErrLeaseLost},
	}
}

func assertLeaseError(t *testing.T, err, want error) {
	t.Helper()
	if want == nil && err != nil {
		t.Fatalf("operation returned an error: %v", err)
	}
	if want != nil && !errors.Is(err, want) {
		t.Fatalf("operation error = %v, want %v", err, want)
	}
}

type battleDB struct {
	row         pgx.Row
	rowQueue    []pgx.Row
	rows        pgx.Rows
	rowsQueue   []pgx.Rows
	queries     []string
	queryArgLog [][]any
	queryErr    error
	execTag     pgconn.CommandTag
	execErr     error
	execArgs    []any
	querySQL    string
	queryArgs   []any
	queryRowSQL string
	beginErr    error
	committed   int
}

// battleTx is a transaction whose statements go to the same double.
type battleTx struct {
	pgx.Tx
	*battleDB
}

func (tx battleTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return tx.battleDB.Exec(ctx, sql, args...)
}

func (tx battleTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return tx.battleDB.Query(ctx, sql, args...)
}

func (tx battleTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return tx.battleDB.QueryRow(ctx, sql, args...)
}

func (tx battleTx) Begin(ctx context.Context) (pgx.Tx, error) { return tx.battleDB.Begin(ctx) }

func (tx battleTx) Commit(context.Context) error { tx.committed++; return nil }

func (tx battleTx) Rollback(context.Context) error { return nil }

func (db *battleDB) Begin(context.Context) (pgx.Tx, error) {
	return battleTx{battleDB: db}, db.beginErr
}

func (db *battleDB) Exec(_ context.Context, _ string, arguments ...any) (pgconn.CommandTag, error) {
	db.execArgs = arguments
	return db.execTag, db.execErr
}

func (db *battleDB) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	db.querySQL = sql
	db.queryArgs = args
	db.queries = append(db.queries, sql)
	db.queryArgLog = append(db.queryArgLog, args)
	if len(db.rowsQueue) > 0 {
		rows := db.rowsQueue[0]
		db.rowsQueue = db.rowsQueue[1:]
		return rows, db.queryErr
	}
	if db.rows == nil {
		return &battleRows{iterationErr: db.queryErr}, db.queryErr
	}
	return db.rows, db.queryErr
}

func (db *battleDB) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	db.queryRowSQL = sql
	if len(db.rowQueue) > 0 {
		row := db.rowQueue[0]
		db.rowQueue = db.rowQueue[1:]
		return row
	}
	if db.row == nil {
		return battleRow(func(...any) error { return pgx.ErrNoRows })
	}
	return db.row
}

type battleRow func(...any) error

func (row battleRow) Scan(destinations ...any) error { return row(destinations...) }

func booleanBattleRow(value bool) battleRow {
	return func(destinations ...any) error {
		*(destinations[0].(*bool)) = value
		return nil
	}
}

func storedBattleRow(snapshot, result []byte) battleRow {
	return func(destinations ...any) error {
		state, _ := json.Marshal(battle.State{BattleID: "battle-1"})
		return assignBattleValues(destinations, []any{
			"battle-1", "scenario-1", "digest", snapshot, uint64(10), state, state, uint64(0),
			"queued", false, 1, result, (*string)(nil), (*string)(nil), time.Now(), (*time.Time)(nil), (*time.Time)(nil), "legacy-admin",
			(*string)(nil), (*string)(nil), (*string)(nil), (*string)(nil), (*int)(nil), (*int)(nil), (*int)(nil),
		})
	}
}

func assignBattleValues(destinations, values []any) error {
	if len(destinations) != len(values) {
		return errors.New("unexpected scan destination count")
	}
	for index := range values {
		destination := reflect.ValueOf(destinations[index])
		value := reflect.ValueOf(values[index])
		if !value.IsValid() {
			destination.Elem().SetZero()
			continue
		}
		destination.Elem().Set(value)
	}
	return nil
}

type battleRows struct {
	scans        []battleRow
	index        int
	iterationErr error
}

func (rows *battleRows) Close()                                       {}
func (rows *battleRows) Err() error                                   { return rows.iterationErr }
func (rows *battleRows) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (rows *battleRows) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (rows *battleRows) Values() ([]any, error)                       { return nil, nil }
func (rows *battleRows) RawValues() [][]byte                          { return nil }
func (rows *battleRows) Conn() *pgx.Conn                              { return nil }
func (rows *battleRows) Next() bool {
	if rows.index >= len(rows.scans) {
		return false
	}
	rows.index++
	return true
}
func (rows *battleRows) Scan(destinations ...any) error {
	return rows.scans[rows.index-1](destinations...)
}
