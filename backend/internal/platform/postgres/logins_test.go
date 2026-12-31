// Checks which addresses give a component's login, and that a refusal shows no password.

package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestParseLoginReadsTheNameAndPassword(t *testing.T) {
	login, err := ParseLogin("app_api", "postgres://app_login:p%40ss%20word@database:5432/app?sslmode=disable")
	if want := (Login{Role: "app_api", Name: "app_login", Password: "p@ss word"}); err != nil || login != want {
		t.Fatalf("login = %+v, %v; want %+v", login, err, want)
	}
}

func TestParseLoginRefusesAnUnusableAddressWithoutRepeatingIt(t *testing.T) {
	for name, address := range map[string]string{
		"not an address":     "postgres://app:secret-word@data base/app",
		"no login":           "postgres://database/secret-word",
		"no password":        "postgres://secret_word@database/app",
		"empty password":     "postgres://secret_word:@database/app",
		"quoted name":        "postgres://App-Login:secret-word@database/app",
		"name is too long":   "postgres://" + strings.Repeat("a", 64) + ":secret-word@database/app",
		"other characters":   "postgres://app:secret-word-%C3%A9@database/app",
		"control characters": "postgres://app:secret-word%0A@database/app",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseLogin("app_api", address)
			if err == nil {
				t.Fatal("address accepted")
			}
			if strings.Contains(strings.ReplaceAll(err.Error(), "_", "-"), "secret-word") {
				t.Fatalf("error repeats the address: %v", err)
			}
		})
	}
}

func TestEnsureLoginsReportsAnUnreachableDatabase(t *testing.T) {
	err := EnsureLogins(t.Context(), "postgres://battlefield@127.0.0.1:1/battlefield?sslmode=disable", nil, time.Second)
	if err == nil || !strings.Contains(err.Error(), "connect to PostgreSQL") {
		t.Fatalf("EnsureLogins against a closed port = %v, want a connection error", err)
	}
}

// sentStatements is a database without the login that keeps what it is asked to run.
type sentStatements struct {
	pgx.Tx
	sent []string
}

type noRow struct{}

func (noRow) Scan(...any) error { return pgx.ErrNoRows }

func (s *sentStatements) QueryRow(context.Context, string, ...any) pgx.Row { return noRow{} }

func (s *sentStatements) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	s.sent = append(s.sent, sql)
	return pgconn.CommandTag{}, nil
}

// PostgreSQL would hash a plain password itself, and its log could then hold the password.
func TestEnsureLoginNeverSendsThePassword(t *testing.T) {
	database := &sentStatements{}
	login := Login{Role: "app_api", Name: "app_login", Password: "secret-word"}
	if err := ensureLogin(t.Context(), database, login); err != nil {
		t.Fatal(err)
	}
	sent := strings.Join(database.sent, "\n")
	if !strings.Contains(sent, `CREATE ROLE "app_login" LOGIN PASSWORD 'SCRAM-SHA-256$4096:`) || strings.Contains(sent, login.Password) {
		t.Fatalf("statements sent: %s", sent)
	}
}
