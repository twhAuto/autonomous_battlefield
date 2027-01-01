// Checks API and migration command options and managed Player startup.

package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/config"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/members"
)

func TestMigrateCommandReportsAnUnreachableDatabase(t *testing.T) {
	withoutComponentDatabases(t)
	t.Setenv("BATTLEFIELD_ENV", "")
	t.Setenv("BATTLEFIELD_AUTH_MODE", "")
	t.Setenv("BATTLEFIELD_AUTH_ENABLED", "false")
	t.Setenv("DATABASE_URL", "postgres://battlefield@127.0.0.1:1/battlefield?sslmode=disable")
	if code := command().Main([]string{"-migrate", "-config", "../../config.yaml"}); code != 1 {
		t.Fatalf("migration against a closed port exited %d, want 1", code)
	}
	if code := command().Main([]string{"-migrate", "up"}); code != 1 {
		t.Fatalf("positional argument exited %d, want 1", code)
	}
}

func TestStartServerStopsWhenItsListenerFails(t *testing.T) {
	err := startServer(context.Background(), apiConfig("bad address"))
	if err == nil || !strings.Contains(err.Error(), "serve:") {
		t.Fatalf("error = %v, want the listener failure", err)
	}
}

func TestStartServerStopsCleanlyOnSignalBeforeTheDatabaseIsReady(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := startServer(ctx, apiConfig("127.0.0.1:0")); err != nil {
		t.Fatalf("shutdown while waiting for the database returned %v", err)
	}
}

// apiConfig serves probes on address and points at a closed database port.
func apiConfig(address string) config.APIConfig {
	return config.APIConfig{
		HTTP:     config.HTTPServer{Address: address, ReadHeaderTimeout: time.Second, ShutdownTimeout: time.Second},
		Database: config.Database{URL: "postgres://battlefield@127.0.0.1:1/battlefield?sslmode=disable", MaxConnections: 1, ConnectTimeout: 10 * time.Millisecond},
	}
}

func TestManagedPlayersDisabledStartsNothing(t *testing.T) {
	store, stop, err := startManagedPlayers(context.Background(), nil, config.Members{}, nil)
	if err != nil || store != nil || stop == nil {
		t.Fatalf("store=%v stop=%v err=%v", store, stop != nil, err)
	}
	stop()
	if repository := membersRepository(nil); repository != nil {
		t.Fatal("a disabled store became a non-nil repository")
	}
	if repository := membersRepository(&members.Store{}); repository == nil {
		t.Fatal("an enabled store became a nil repository")
	}
}

func TestManagedPlayersRejectInvalidConfiguredPlayer(t *testing.T) {
	_, _, err := startManagedPlayers(context.Background(), nil, config.Members{Enabled: true}, map[string]authn.Role{"user@localhost": authn.Player})
	if err == nil {
		t.Fatal("invalid configured Player accepted")
	}
}

func TestStartServerReportsTracingConfigurationErrors(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "2")
	if err := startServer(context.Background(), apiConfig("127.0.0.1:0")); err == nil || !strings.Contains(err.Error(), "configure tracing") {
		t.Fatalf("error = %v", err)
	}
}

// withoutComponentDatabases keeps addresses that a developer has exported out of a test.
func withoutComponentDatabases(t *testing.T) {
	t.Helper()
	for _, name := range []string{"API_DATABASE_URL", "ENGINE_DATABASE_URL", "AI_GATEWAY_DATABASE_URL"} {
		t.Setenv(name, "")
	}
}

func TestMigrateCommandAppliesPendingMigrations(t *testing.T) {
	withoutComponentDatabases(t)
	t.Setenv("BATTLEFIELD_ENV", "")
	t.Setenv("BATTLEFIELD_AUTH_MODE", "")
	t.Setenv("BATTLEFIELD_AUTH_ENABLED", "false")
	t.Setenv("DATABASE_URL", testDatabaseURL(t))
	if code := command().Main([]string{"-migrate", "-config", "../../config.yaml"}); code != 0 {
		t.Fatalf("migration exited %d, want 0", code)
	}
}

// Creating the schema takes many statements longer than the limits here, so this fails once
// the migration runs under them.
func TestMigrationsRunWithoutTheDatabaseTimeLimits(t *testing.T) {
	withoutComponentDatabases(t)
	address, err := url.Parse(testDatabaseURL(t))
	if err != nil {
		t.Fatal("test database URL is not a URL")
	}
	owner, err := pgx.Connect(t.Context(), address.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(context.Background()) })
	schema := fmt.Sprintf("migration_limits_%d", time.Now().UnixNano())
	if _, err := owner.Exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = owner.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE") })
	query := address.Query()
	query.Set("search_path", schema)
	address.RawQuery = query.Encode()
	if err := applyMigrations(t.Context(), config.Database{
		URL: address.String(), ConnectTimeout: 5 * time.Second, StatementTimeout: time.Millisecond, IdleInTransactionTimeout: time.Millisecond,
	}); err != nil {
		t.Fatalf("migrations under the time limits of the services: %v", err)
	}
}

func TestMigrateCommandCreatesTheComponentLogins(t *testing.T) {
	address, err := url.Parse(testDatabaseURL(t))
	if err != nil {
		t.Fatal("test database URL is not a URL")
	}
	owner, err := pgx.Connect(t.Context(), address.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(context.Background()) })
	t.Setenv("BATTLEFIELD_ENV", "")
	t.Setenv("BATTLEFIELD_AUTH_MODE", "")
	t.Setenv("BATTLEFIELD_AUTH_ENABLED", "false")
	t.Setenv("DATABASE_URL", address.String())
	// Each component may read battles, or not, and may not delete them.
	components := []struct {
		variable, login string
		readsBattles    bool
	}{
		{"API_DATABASE_URL", "command_test_api", true},
		{"ENGINE_DATABASE_URL", "command_test_engine", true},
		{"AI_GATEWAY_DATABASE_URL", "command_test_gateway", false},
	}
	for _, component := range components {
		t.Cleanup(func() { _, _ = owner.Exec(context.Background(), "DROP ROLE IF EXISTS "+component.login) })
		address.User = url.UserPassword(component.login, "a password")
		t.Setenv(component.variable, address.String())
	}
	if code := command().Main([]string{"-migrate", "-config", "../../config.yaml"}); code != 0 {
		t.Fatalf("migration exited %d, want 0", code)
	}
	for _, component := range components {
		db, err := pgx.Connect(t.Context(), os.Getenv(component.variable))
		if err != nil {
			t.Fatalf("sign in with %s: %v", component.variable, err)
		}
		t.Cleanup(func() { _ = db.Close(context.Background()) })
		if _, err := db.Exec(t.Context(), "SELECT id FROM battle_runs LIMIT 1"); (err == nil) != component.readsBattles {
			t.Errorf("%s reads battles: %v", component.login, err)
		}
		if _, err := db.Exec(t.Context(), "DELETE FROM battle_runs WHERE false"); err == nil {
			t.Errorf("%s may delete battles", component.login)
		}
	}
}

func TestMigrationNamesAnUnusableComponentAddressAndChangesNothing(t *testing.T) {
	withoutComponentDatabases(t)
	for address, want := range map[string]string{
		"postgres://engine@127.0.0.1:1/battlefield":                            "the login must have a password",
		"postgres://engine:replace-with-generated-password@127.0.0.1:1/battle": "must not use the password of .env.example",
	} {
		t.Setenv("ENGINE_DATABASE_URL", address)
		// The database is unreachable, so this error must come before the migration.
		err := applyMigrations(t.Context(), apiConfig("").Database)
		if err == nil || !strings.Contains(err.Error(), "ENGINE_DATABASE_URL") || !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %v, want %q", err, want)
		}
	}
}

func TestStartServerStopsWhenInitializationFails(t *testing.T) {
	databaseURL := testDatabaseURL(t)
	for name, change := range map[string]func(*config.APIConfig){
		"result cache": func(c *config.APIConfig) { c.ResultCache = config.ResultCache{URL: "redis://127.0.0.1:1"} },
		"managed Players": func(c *config.APIConfig) {
			c.Members = config.Members{Enabled: true}
			c.Auth.Roles = map[string]authn.Role{"user@localhost": authn.Player}
		},
	} {
		t.Run(name, func(t *testing.T) {
			configuration := apiConfig("127.0.0.1:0")
			configuration.Database.URL = databaseURL
			configuration.Database.ConnectTimeout = 5 * time.Second
			change(&configuration)
			if err := startServer(context.Background(), configuration); err == nil || !strings.Contains(err.Error(), "initialize:") {
				t.Fatalf("error = %v, want an initialization failure", err)
			}
		})
	}
}

func testDatabaseURL(t *testing.T) string {
	t.Helper()
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	return databaseURL
}
