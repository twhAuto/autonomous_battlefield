package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// testRoles creates two roles without a login, as migrations do for components. Roles are
// shared by every schema of a server, so each test has its own.
func testRoles(t *testing.T, admin *sql.DB) (api, engine string) {
	t.Helper()
	prefix := fmt.Sprintf("logins_test_%d", time.Now().UnixNano())
	api, engine = prefix+"_api", prefix+"_engine"
	for _, role := range []string{api, engine} {
		execute(t, admin, "CREATE ROLE "+role+" NOLOGIN")
		dropRole(t, admin, role)
	}
	return api, engine
}

func dropRole(t *testing.T, admin *sql.DB, role string) {
	t.Cleanup(func() {
		// A role that still has rights on a table cannot be dropped.
		_, _ = admin.ExecContext(context.Background(), "DROP OWNED BY "+role)
		_, _ = admin.ExecContext(context.Background(), "DROP ROLE IF EXISTS "+role)
	})
}

func execute(t *testing.T, db *sql.DB, statement string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), statement); err != nil {
		t.Fatal(err)
	}
}

// signIn connects to the test database as login.
func signIn(t *testing.T, login Login) (*pgx.Conn, error) {
	t.Helper()
	address, err := url.Parse(testDatabaseURL(t))
	if err != nil {
		t.Fatal("test database URL is not a URL")
	}
	address.User = url.UserPassword(login.Name, login.Password)
	connection, err := pgx.Connect(t.Context(), address.String())
	if err == nil {
		t.Cleanup(func() { _ = connection.Close(context.Background()) })
	}
	return connection, err
}

func ensureLogins(t *testing.T, logins ...Login) error {
	t.Helper()
	return EnsureLogins(t.Context(), testDatabaseURL(t), logins, 5*time.Second)
}

func TestEnsureLoginsCreatesALoginWithOnlyItsRole(t *testing.T) {
	_, schema, admin := privateSchemaURL(t)
	api, engine := testRoles(t, admin)
	execute(t, admin, "CREATE TABLE "+schema+".battles (id int)")
	execute(t, admin, "GRANT USAGE ON SCHEMA "+schema+" TO "+api+", "+engine)
	execute(t, admin, "GRANT SELECT ON "+schema+".battles TO "+api)
	apiLogin := Login{Role: api, Name: api + "_login", Password: `first 'quoted' \ password`}
	engineLogin := Login{Role: engine, Name: engine + "_login", Password: "engine-password"}
	dropRole(t, admin, apiLogin.Name)
	dropRole(t, admin, engineLogin.Name)
	if err := ensureLogins(t, apiLogin, engineLogin); err != nil {
		t.Fatal(err)
	}

	readBattles := "SELECT id FROM " + schema + ".battles"
	if _, err := signInWithOnlyItsRole(t, apiLogin).Exec(t.Context(), readBattles); err != nil {
		t.Fatalf("the API cannot read its table: %v", err)
	}
	_, err := signInWithOnlyItsRole(t, engineLogin).Exec(t.Context(), readBattles)
	var refused *pgconn.PgError
	if !errors.As(err, &refused) || refused.Code != "42501" {
		t.Fatalf("the engine reads the API's table: %v", err)
	}
}

// signInWithOnlyItsRole also checks that login belongs to its role and has no other power.
func signInWithOnlyItsRole(t *testing.T, login Login) *pgx.Conn {
	t.Helper()
	connection, err := signIn(t, login)
	if err != nil {
		t.Fatalf("sign in as %s: %v", login.Name, err)
	}
	var roles string
	var powerful bool
	err = connection.QueryRow(t.Context(), `SELECT string_agg(rolname, ' ' ORDER BY rolname),
			bool_or(rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls)
		FROM pg_roles WHERE pg_has_role(current_user, oid, 'member')`).Scan(&roles, &powerful)
	if want := login.Role + " " + login.Name; err != nil || roles != want || powerful {
		t.Fatalf("%s belongs to %q (powerful: %t), %v; want %q", login.Name, roles, powerful, err, want)
	}
	return connection
}

func TestEnsureLoginsSetsAChangedPassword(t *testing.T) {
	_, _, admin := privateSchemaURL(t)
	api, _ := testRoles(t, admin)
	before := Login{Role: api, Name: api + "_login", Password: "first-password"}
	after := before
	after.Password = "second-password"
	dropRole(t, admin, before.Name)
	for _, login := range []Login{before, after} {
		if err := ensureLogins(t, login); err != nil {
			t.Fatal(err)
		}
		if _, err := signIn(t, login); err != nil {
			t.Fatalf("sign in with the password just set: %v", err)
		}
	}
	if _, err := signIn(t, before); err == nil {
		t.Fatal("the old password still works")
	}
	var stored string
	if err := admin.QueryRowContext(t.Context(), "SELECT rolpassword FROM pg_authid WHERE rolname=$1", after.Name).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "SCRAM-SHA-256$4096:") || strings.Contains(stored, after.Password) {
		t.Fatal("the password is not stored as a SCRAM-SHA-256 hash")
	}
}

func TestEnsureLoginsRefusesALoginThatIsNotTheComponents(t *testing.T) {
	databaseURL := testDatabaseURL(t)
	_, schema, admin := privateSchemaURL(t)
	api, engine := testRoles(t, admin)
	own, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal("invalid test database configuration")
	}
	first := api + "_login"
	dropRole(t, admin, first)
	// Each operator's login has one thing that a component's login does not.
	powerful, plain, reader, owner := api+"_powerful", api+"_plain", api+"_reader", api+"_owner"
	operators := []string{powerful, plain, reader, owner}
	for _, operator := range operators {
		execute(t, admin, "CREATE ROLE "+operator+" LOGIN PASSWORD 'operator-password'")
		dropRole(t, admin, operator)
	}
	execute(t, admin, "ALTER ROLE "+powerful+" CREATEDB")
	execute(t, admin, "GRANT "+engine+" TO "+powerful+", "+reader+", "+owner)
	execute(t, admin, "CREATE TABLE "+schema+".notes (id int)")
	execute(t, admin, "GRANT SELECT ON "+schema+".notes TO "+reader)
	execute(t, admin, "CREATE TABLE "+schema+".reports (id int)")
	execute(t, admin, "ALTER TABLE "+schema+".reports OWNER TO "+owner)

	for name, taken := range map[string]string{
		"the migration's own login":   own.User,
		"a login that may do more":    powerful,
		"a login without the role":    plain,
		"a login with a direct grant": reader,
		"a login that owns a table":   owner,
		"a component's role":          engine,
		"another component's login":   first,
	} {
		t.Run(name, func(t *testing.T) {
			err := ensureLogins(t, Login{Role: api, Name: first, Password: "password"}, Login{Role: engine, Name: taken, Password: "taken-over"})
			if err == nil || !strings.Contains(err.Error(), "not only this component's login") {
				t.Fatalf("error = %v, want a refusal", err)
			}
			var created bool
			if err := admin.QueryRowContext(t.Context(), "SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname=$1)", first).Scan(&created); err != nil || created {
				t.Fatalf("the refused run left a login behind: %t, %v", created, err)
			}
		})
	}
	for _, operator := range operators {
		if _, err := signIn(t, Login{Name: operator, Password: "operator-password"}); err != nil {
			t.Fatalf("the password of %s changed: %v", operator, err)
		}
	}
}

func TestEnsureLoginsReportsARoleThatDoesNotExist(t *testing.T) {
	_, _, admin := privateSchemaURL(t)
	api, _ := testRoles(t, admin)
	login := Login{Role: api + "_missing", Name: api + "_login", Password: "password"}
	dropRole(t, admin, login.Name)
	if err := ensureLogins(t, login); err == nil || !strings.Contains(err.Error(), "grant role") {
		t.Fatalf("error = %v, want a missing role", err)
	}
}

func TestEnsureLoginsNeedsNoSuperuser(t *testing.T) {
	_, _, admin := privateSchemaURL(t)
	prefix := fmt.Sprintf("logins_test_%d", time.Now().UnixNano())
	owner := Login{Name: prefix + "_owner", Password: "owner-password"}
	execute(t, admin, "CREATE ROLE "+owner.Name+" LOGIN CREATEROLE PASSWORD '"+owner.Password+"'")
	dropRole(t, admin, owner.Name)
	connection, err := signIn(t, owner)
	if err != nil {
		t.Fatal(err)
	}
	// The owner creates the role too, as a migration does.
	login := Login{Role: prefix + "_api", Name: prefix + "_login", Password: "first-password"}
	dropRole(t, admin, login.Role)
	dropRole(t, admin, login.Name)
	if _, err := connection.Exec(t.Context(), "CREATE ROLE "+login.Role+" NOLOGIN"); err != nil {
		t.Fatal(err)
	}
	for _, password := range []string{"first-password", "second-password"} {
		login.Password = password
		if err := EnsureLogins(t.Context(), connection.Config().ConnString(), []Login{login}, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		signInWithOnlyItsRole(t, login)
	}
}
