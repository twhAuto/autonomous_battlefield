// Creates the logins that an application's components sign in with.

package postgres

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

// Login is what one component signs in with. It has the rights of Role and no others.
type Login struct {
	Role     string
	Name     string
	Password string
}

// PostgreSQL shortens a longer name.
var loginName = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,62}$`)

// Other characters have several encodings, which PostgreSQL makes equal before it hashes.
var loginPassword = regexp.MustCompile(`^[\x20-\x7e]+$`)

// ParseLogin takes a login from the address that its component connects to. An error never
// repeats the address, because it holds the password.
func ParseLogin(role, address string) (Login, error) {
	parsed, err := url.Parse(address)
	if err != nil {
		return Login{}, errors.New("not a valid address")
	}
	password, _ := parsed.User.Password()
	login := Login{Role: role, Name: parsed.User.Username(), Password: password}
	if !loginName.MatchString(login.Name) {
		return Login{}, errors.New("the login must have a name of lowercase letters, digits, hyphens and underscores")
	}
	if !loginPassword.MatchString(login.Password) {
		return Login{}, errors.New("the login must have a password of printable ASCII characters")
	}
	return login, nil
}

// EnsureLogins creates each login or sets its password, and grants it its role. Either all
// of them are ready afterwards or nothing changed. PostgreSQL receives only a hash of a
// password, so none can reach its log.
func EnsureLogins(ctx context.Context, url string, logins []Login, connectTimeout time.Duration) error {
	connectionContext, cancelConnection := context.WithTimeout(ctx, connectTimeout)
	connection, err := pgx.Connect(connectionContext, url)
	cancelConnection()
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer func() { _ = connection.Close(context.WithoutCancel(ctx)) }()

	return pgx.BeginFunc(ctx, connection, func(tx pgx.Tx) error {
		for _, login := range logins {
			if err := ensureLogin(ctx, tx, login); err != nil {
				return fmt.Errorf("login of %s: %w", login.Role, err)
			}
		}
		return nil
	})
}

func ensureLogin(ctx context.Context, tx pgx.Tx, login Login) error {
	// An existing login is this component's if the component's role is all it has. Any other
	// belongs to someone else: an operator, the application's own login or another component.
	// pg_shdepend lists what a role owns and what was granted to it directly.
	var reusable bool
	err := tx.QueryRow(ctx, `
		SELECT r.rolcanlogin AND r.rolname <> session_user
			AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication OR r.rolbypassrls)
			AND ARRAY(
				SELECT granted.rolname::text FROM pg_auth_members m JOIN pg_roles granted ON granted.oid = m.roleid
				WHERE m.member = r.oid) = ARRAY[$2::text]
			AND NOT EXISTS (SELECT 1 FROM pg_shdepend WHERE refclassid = 'pg_authid'::regclass AND refobjid = r.oid)
		FROM pg_roles r WHERE r.rolname = $1`, login.Name, login.Role).Scan(&reusable)
	command := "ALTER"
	if errors.Is(err, pgx.ErrNoRows) {
		command, reusable, err = "CREATE", true, nil
	}
	if err != nil {
		return fmt.Errorf("read role: %w", err)
	}
	if !reusable {
		return fmt.Errorf("role %q exists and is not only this component's login; choose another name", login.Name)
	}

	hash, err := scramHash(login.Password)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	name := pgx.Identifier{login.Name}.Sanitize()
	// These statements take no parameters. The hash holds only base64 and separators.
	if _, err := tx.Exec(ctx, fmt.Sprintf("%s ROLE %s LOGIN PASSWORD '%s'", command, name, hash)); err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf("GRANT %s TO %s", pgx.Identifier{login.Role}.Sanitize(), name)); err != nil {
		return fmt.Errorf("grant role: %w", err)
	}
	return nil
}

// scramHash returns the form in which PostgreSQL stores a password for SCRAM-SHA-256
// (RFC 5803), with PostgreSQL's own number of iterations.
func scramHash(password string) (string, error) {
	const iterations = 4096
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", err
	}
	sign := func(message string) []byte {
		mac := hmac.New(sha256.New, salted)
		mac.Write([]byte(message))
		return mac.Sum(nil)
	}
	storedKey := sha256.Sum256(sign("Client Key"))
	encode := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", iterations, encode(salt), encode(storedKey[:]), encode(sign("Server Key"))), nil
}
