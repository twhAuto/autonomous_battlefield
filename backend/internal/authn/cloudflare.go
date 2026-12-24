package authn

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Cloudflare verifies Access application JWTs against a fixed issuer's public keys.
// Keys expire after keyLifetime; refresh attempts (including unknown kids) are bounded.
type Cloudflare struct {
	ResolveMember    func(context.Context, string) Role
	Issuer, Audience string
	GuestAudience    string
	CIClientID       string
	Roles            map[string]Role
	Client           *http.Client
	now              func() time.Time
	// keysLoaded is set by the first successful download and never cleared.
	keysLoaded atomic.Bool
	// mu guards the fields below. nextRefresh is the earliest next download, and
	// keyFailures counts the failures since the last success.
	mu                   sync.Mutex
	keys                 map[string]*rsa.PublicKey
	fetched, nextRefresh time.Time
	keyFailure           string
	keyFailures          int
}

const (
	keyLifetime = time.Hour
	// keyRefreshInterval spaces refreshes for unknown key IDs and caps the wait after
	// repeated failures, which starts at keyRetryDelay and doubles.
	keyRefreshInterval = 30 * time.Second
	keyRetryDelay      = time.Second
)

func (c *Cloudflare) key(ctx context.Context, kid string) (*rsa.PublicKey, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.currentTime()
	if now.Sub(c.fetched) < keyLifetime && c.keys[kid] != nil {
		return c.keys[kid], ""
	}
	if now.Before(c.nextRefresh) {
		if c.keyFailure != "" {
			return nil, c.keyFailure
		}
		return nil, "jwks_refresh_throttled"
	}
	if reason := c.refreshKeys(ctx); reason != "" {
		return nil, reason
	}
	if c.keys[kid] == nil {
		return nil, "jwks_kid_unknown"
	}
	return c.keys[kid], ""
}

// loadKeys downloads the first signing keys before any request needs them. It retries
// until a download succeeds, by this call or by a request, or ctx ends.
func (c *Cloudflare) loadKeys(ctx context.Context) {
	for {
		reason, wait := c.loadKeysOnce(ctx)
		if reason == "" {
			slog.InfoContext(ctx, "access_keys_loaded")
			return
		}
		slog.WarnContext(ctx, "access_keys_load_failed", "reason", reason, "retry_in", wait.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (c *Cloudflare) loadKeysOnce(ctx context.Context) (reason string, wait time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.keysLoaded.Load() {
		return "", 0
	}
	if reason = c.keyFailure; !c.currentTime().Before(c.nextRefresh) {
		reason = c.refreshKeys(ctx)
	}
	return reason, c.nextRefresh.Sub(c.currentTime())
}

// refreshKeys downloads the signing keys and schedules the earliest next attempt. The
// caller holds mu. A failure keeps keys that are still within their lifetime.
func (c *Cloudflare) refreshKeys(ctx context.Context) string {
	keys, reason := c.downloadKeys(ctx)
	// The wait starts after the download, so requests queued behind a slow failure
	// share its outcome instead of each repeating it.
	now := c.currentTime()
	c.keyFailure = reason
	if reason != "" {
		c.nextRefresh = now.Add(min(keyRetryDelay<<min(c.keyFailures, 5), keyRefreshInterval))
		c.keyFailures++
		return reason
	}
	c.keys, c.fetched, c.keyFailures, c.nextRefresh = keys, now, 0, now.Add(keyRefreshInterval)
	c.keysLoaded.Store(true)
	return ""
}

func (c *Cloudflare) downloadKeys(ctx context.Context) (map[string]*rsa.PublicKey, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Issuer+"/cdn-cgi/access/certs", nil)
	if err != nil {
		return nil, "jwks_request_invalid"
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("JWKS redirects refused") }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, keyFetchFailure(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "jwks_http_" + strconv.Itoa(resp.StatusCode)
	}
	var document struct{ Keys []signingKey }
	if json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&document) != nil {
		return nil, "jwks_json_invalid"
	}
	keys := parseSigningKeys(document.Keys)
	if len(keys) == 0 {
		return nil, "jwks_keys_invalid"
	}
	return keys, ""
}

func (c *Cloudflare) currentTime() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

type signingKey struct{ Kid, Kty, Alg, Use, N, E string }

func parseSigningKeys(documentKeys []signingKey) map[string]*rsa.PublicKey {
	keys := make(map[string]*rsa.PublicKey)
	for _, j := range documentKeys {
		if j.Kty != "RSA" || j.Kid == "" || (j.Alg != "" && j.Alg != "RS256") || (j.Use != "" && j.Use != "sig") {
			continue
		}
		n, e := decode(j.N), decode(j.E)
		if len(n) < 256 || len(e) == 0 || len(e) > 4 {
			continue
		}
		exponent := new(big.Int).SetBytes(e).Int64()
		if exponent < 3 || exponent > 2147483647 || exponent%2 == 0 {
			continue
		}
		if keys[j.Kid] != nil {
			return nil
		}
		keys[j.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(exponent)}
	}
	return keys
}

func decode(s string) []byte { b, _ := base64.RawURLEncoding.DecodeString(s); return b }
func (c *Cloudflare) Authenticate(r *http.Request) (Actor, bool) {
	reject := func(reason string) (Actor, bool) { reportAuthFailure(r.Context(), reason); return Actor{}, false }
	values := r.Header.Values("Cf-Access-Jwt-Assertion")
	if len(values) == 0 {
		return reject("assertion_missing")
	}
	if len(values) != 1 {
		return reject("assertion_duplicate")
	}
	if len(values[0]) > 16384 {
		return reject("assertion_oversized")
	}
	parts := strings.Split(values[0], ".")
	if len(parts) != 3 {
		return reject("token_format_invalid")
	}
	var header struct{ Alg, Kid string }
	if json.Unmarshal(decode(parts[0]), &header) != nil || header.Alg != "RS256" || header.Kid == "" {
		return reject("token_header_invalid")
	}
	key, reason := c.key(r.Context(), header.Kid)
	if key == nil {
		return reject(reason)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], decode(parts[2])) != nil {
		return reject("signature_invalid")
	}
	var claims accessClaims
	if json.Unmarshal(decode(parts[1]), &claims) != nil {
		return reject("claims_json_invalid")
	}
	if reason := c.claimsFailure(claims, c.currentTime()); reason != "" {
		return reject(reason)
	}
	actor, ok := c.actorWithContext(r.Context(), claims)
	if !ok {
		return reject(c.identityFailure(claims))
	}
	return actor, true
}

type accessClaims struct {
	Iss, Sub, Email, Type string
	CommonName            string `json:"common_name"`
	Aud                   accessAudience
	Exp, Iat, Nbf         int64
}

// guestToken reports a token for the guest Access application. A token naming both
// applications is treated as a guest's, the lesser of the two.
func (c *Cloudflare) guestToken(claims accessClaims) bool {
	return c.GuestAudience != "" && slices.Contains(claims.Aud, c.GuestAudience)
}

// managedRole admits only the roles a managed member can hold, so stored membership
// can never grant Admin.
func managedRole(role Role) Role {
	if role == Player || role == Tester {
		return role
	}
	return ""
}

// Service identities are explicitly enrolled and never inherit a human role. Guest
// tokens map to Guest whatever the email, so a configured or managed identity
// signing in through the guest application never gains more.
func (c *Cloudflare) actorWithContext(ctx context.Context, claims accessClaims) (Actor, bool) {
	if c.guestToken(claims) {
		email := strings.ToLower(strings.TrimSpace(claims.Email))
		if claims.CommonName != "" || claims.Sub == "" || email == "" {
			return Actor{}, false
		}
		return Actor{ID: c.Issuer + "|" + claims.Sub, Email: email, Role: Guest}, true
	}
	if claims.CommonName != "" {
		if c.CIClientID == "" || claims.CommonName != c.CIClientID || claims.Type != "app" || claims.Sub != "" || claims.Email != "" {
			return Actor{}, false
		}
		return Actor{ID: c.Issuer + "|service:" + claims.CommonName, Role: CI}, true
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	role := c.Roles[email]
	if claims.Sub != "" && email != "" && c.ResolveMember != nil && role != Admin && role != Tester {
		role = managedRole(c.ResolveMember(ctx, email))
	}
	if claims.Sub == "" || email == "" || (role != Player && role != Tester && role != Admin) {
		return Actor{}, false
	}
	return Actor{ID: c.Issuer + "|" + claims.Sub, Email: email, Role: role}, true
}
