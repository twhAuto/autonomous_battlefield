// Overlaps membership transactions in PostgreSQL: the order in which they take locks, and a
// sync that a change overtakes.

package members

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/postgrestest"
)

// serializationFailure is how PostgreSQL refuses a repeatable-read transaction whose rows
// another one has changed.
const serializationFailure = "40001"

// sqlState returns the SQLSTATE of a database error, the text of any other, or "" for nil.
func sqlState(err error) string {
	var database *pgconn.PgError
	if errors.As(err, &database) {
		return database.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// whileChanging runs write against a change that has locked the state row and then goes on to
// the member rows, and returns how write ended. If write held a member row while it waits for
// the state row, PostgreSQL would end one of the two as a deadlock.
func whileChanging(t *testing.T, s *Store, write func() error) error {
	t.Helper()
	ctx := context.Background()
	change, err := s.DB.Begin(ctx)
	must(t, err)
	defer rollback(change)
	_, err = change.Exec(ctx, "SELECT id FROM player_membership_sync WHERE id FOR UPDATE")
	must(t, err)
	written := make(chan error, 1)
	go func() { written <- write() }()
	postgrestest.WaitForWaiters(t, s.DB, change, 1)
	_, err = change.Exec(ctx, "UPDATE player_members SET updated_at=updated_at")
	must(t, err)
	_, err = change.Exec(ctx, "UPDATE player_membership_sync SET version=version+1 WHERE id")
	must(t, err)
	must(t, change.Commit(ctx))
	return <-written
}

func TestMembershipWritersLockTheStateRowBeforeMembers(t *testing.T) {
	s, ctx := testStore(t), context.Background()
	const leaving, expired = "leaving@example.com", "expired@example.com"
	must(t, s.Change(ctx, "owner", leaving, "", true, ""))
	must(t, s.Change(ctx, "owner", expired, "", true, ""))
	must(t, s.Change(ctx, "owner", "", member(t, s, expired).ID, false, ""))
	must(t, s.Reconcile(ctx))
	age(t, s, expired, removedRetention+time.Hour)
	leavingID := member(t, s, leaving).ID
	promoted := &Store{DB: s.DB, Roles: map[string]authn.Role{"seed@example.com": authn.Admin}, Writer: s.Writer}

	// Each writer has a member row to change; the sync has the one that the removal leaves.
	for _, writer := range []struct {
		name  string
		write func() error
		want  string
	}{
		{"removal", func() error { return s.Change(ctx, "owner", "", leavingID, false, "") }, ""},
		{"sync", func() error { return s.Reconcile(ctx) }, serializationFailure},
		{"purge", func() error { _, err := s.Purge(ctx); return err }, ""},
		{"start with a new Admin", func() error { return promoted.Initialize(ctx) }, ""},
	} {
		if got := sqlState(whileChanging(t, s, writer.write)); got != writer.want {
			t.Errorf("%s ended with %q, want %q", writer.name, got, writer.want)
		}
	}
	if member(t, s, leaving).Desired || member(t, s, "seed@example.com").Desired || stored(t, s, expired) {
		t.Error("a writer that waited did not make its change")
	}
}

// A sync makes one attempt. When a change commits during the call to Cloudflare, the database
// keeps neither a confirmation nor a backoff, whatever Cloudflare answered. The list that
// Cloudflare may have accepted is then out of date, and the next sync replaces it.
func TestASyncThatAChangeOvertakesIsLeftToTheNext(t *testing.T) {
	for name, answer := range map[string]error{"accepted": nil, "refused": errors.New("Cloudflare returned HTTP 429")} {
		t.Run(name, func(t *testing.T) { testOvertakenSync(t, answer) })
	}
}

func testOvertakenSync(t *testing.T, answer error) {
	s, ctx := testStore(t), context.Background()
	calls := 0
	var sent []string
	s.Writer = groupFunc(func(ctx context.Context, emails []string) error {
		sent = emails
		if calls++; calls > 1 {
			return nil
		}
		if err := s.Change(ctx, "owner", "late@example.com", "", true, ""); err != nil {
			t.Error(err)
		}
		return answer
	})
	if got := sqlState(s.Reconcile(ctx)); got != serializationFailure || calls != 1 {
		t.Fatalf("sync ended with %q after %d calls, want %q after one", got, calls, serializationFailure)
	}
	var attempts int
	var due bool
	must(t, s.DB.QueryRow(ctx, "SELECT attempts,next_attempt<=now() FROM player_membership_sync WHERE id").Scan(&attempts, &due))
	if attempts != 0 || !due || allowed(s, ctx, "seed@example.com") {
		t.Fatalf("the sync left %d attempts, due %t, seed allowed %t", attempts, due, allowed(s, ctx, "seed@example.com"))
	}
	must(t, s.Reconcile(ctx))
	if calls != 2 || !slices.Equal(sent, []string{"late@example.com", "seed@example.com"}) ||
		!allowed(s, ctx, "seed@example.com") || !allowed(s, ctx, "late@example.com") {
		t.Fatalf("the next sync did not repair it: %d calls, the last with %v", calls, sent)
	}
}
