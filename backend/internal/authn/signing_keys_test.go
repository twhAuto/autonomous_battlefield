// Checks that Access signing keys load before traffic, and how failed downloads are
// retried.

package authn

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// keyServer answers key downloads: the first failures with an error, then with one key.
type keyServer struct {
	failures int
	calls    int
	kid      string
	key      *rsa.PublicKey
}

func (s *keyServer) RoundTrip(*http.Request) (*http.Response, error) {
	s.calls++
	if s.calls <= s.failures {
		return nil, errors.New("connection reset")
	}
	document, _ := json.Marshal(map[string]any{"keys": []map[string]string{{"kid": s.kid, "kty": "RSA",
		"n": base64.RawURLEncoding.EncodeToString(s.key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(s.key.E)).Bytes())}}})
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(document)))}, nil
}

func keyManager(t *testing.T, failures int) (*Manager, *keyServer) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := &keyServer{failures: failures, kid: "current", key: &key.PublicKey}
	manager := NewManager(Config{Mode: ModeCloudflare, Issuer: "https://issuer.example"})
	manager.cloudflare.Client = &http.Client{Transport: server}
	return manager, server
}

func TestPrepareLoadsSigningKeysBeforeTheFirstToken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		manager, server := keyManager(t, 3)
		if manager.Ready() {
			t.Fatal("ready before any signing key was loaded")
		}
		started := time.Now()
		manager.Prepare(t.Context())
		// Three failures wait 1, 2 and 4 seconds.
		if waited := time.Since(started); !manager.Ready() || server.calls != 4 || waited != 7*time.Second {
			t.Fatalf("ready=%t after %d downloads and %s", manager.Ready(), server.calls, waited)
		}
		if key, reason := manager.cloudflare.key(t.Context(), "current"); key == nil || reason != "" || server.calls != 4 {
			t.Fatalf("first token: key=%v reason=%q downloads=%d, want the loaded key", key, reason, server.calls)
		}
		manager.Prepare(t.Context())
		if server.calls != 4 {
			t.Fatal("loaded keys were downloaded again")
		}

		// A rotated key ID still refreshes, at most once per interval.
		server.kid = "rotated"
		if _, reason := manager.cloudflare.key(t.Context(), "rotated"); reason != "jwks_refresh_throttled" {
			t.Fatalf("reason=%q, want a throttled refresh", reason)
		}
		time.Sleep(keyRefreshInterval)
		if key, reason := manager.cloudflare.key(t.Context(), "rotated"); key == nil || server.calls != 5 {
			t.Fatalf("rotated key: reason=%q downloads=%d", reason, server.calls)
		}
	})
}

func TestPrepareStopsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		manager, server := keyManager(t, 1000)
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		manager.Prepare(ctx)
		// Waits of 1, 2, 4, 8 and 16 seconds, then one attempt every 30 seconds.
		if manager.Ready() || server.calls != 8 {
			t.Fatalf("ready=%t after %d downloads in two minutes, want 8 bounded attempts", manager.Ready(), server.calls)
		}
	})
}

func TestFailedRefreshRecoversWithinSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		manager, server := keyManager(t, 0)
		manager.Prepare(t.Context())
		time.Sleep(keyLifetime)
		server.failures = server.calls + 1
		for range 3 {
			if key, reason := manager.cloudflare.key(t.Context(), "current"); key != nil || reason != "jwks_transport_failed" {
				t.Fatalf("key=%v reason=%q, want the failure", key, reason)
			}
		}
		if server.calls != 2 || !manager.Ready() {
			t.Fatalf("downloads=%d ready=%t, want one shared failure on a ready API", server.calls, manager.Ready())
		}
		time.Sleep(keyRetryDelay)
		if key, reason := manager.cloudflare.key(t.Context(), "current"); key == nil || reason != "" {
			t.Fatalf("after the retry delay: key=%v reason=%q", key, reason)
		}
	})
}

func TestOnlyCloudflareModeWaitsForKeys(t *testing.T) {
	for name, config := range map[string]Config{"password": {Enabled: true, SessionSecret: "secret"}, "disabled": {}} {
		manager := NewManager(config)
		if !manager.Ready() {
			t.Errorf("%s mode is not ready", name)
		}
		manager.Prepare(t.Context())
	}
}
