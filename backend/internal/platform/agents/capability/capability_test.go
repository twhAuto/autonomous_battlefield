// Checks capability tokens round-trip, reject wrong secrets, malformed and expired tokens,
// and never panic on arbitrary input.

package capability

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

const testSecret = "demo-secret-not-real-0123456789abcdef"

func grant(requestID string) Grant { return Grant{TaskType: "answer", RequestID: requestID} }

// Tokens already handed to a model session must keep verifying, so the format is fixed.
func TestMintKeepsTokenFormat(t *testing.T) {
	const requestID = "9f2c1e4a-7b3d-5e21-8c4f-1a2b3c4d5e6f"
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"taskType":"answer","requestId":"` + requestID + `","expiresAt":1794400000250}`))
	want := payload + ".i9TK8iYUbrnvuxz82rbk9tCXC0uoBwXOyyGnPVFpsTM"
	got, err := Mint(testSecret, grant(requestID), time.UnixMilli(1794400000250))
	if err != nil || got != want {
		t.Fatalf("Mint=%q,%v want %q", got, err, want)
	}
}

func TestVerifyReportsWhyATokenIsRejected(t *testing.T) {
	expires := time.Unix(1794400000, 0)
	token, err := Mint(testSecret, grant("request"), expires)
	if err != nil {
		t.Fatal(err)
	}
	other, err := Mint(testSecret, grant("another-request"), expires)
	if err != nil {
		t.Fatal(err)
	}
	payload, signature, _ := strings.Cut(token, ".")
	otherPayload, _, _ := strings.Cut(other, ".")
	for name, test := range map[string]struct {
		secret, token string
		now           time.Time
		want          string
	}{
		"tampered payload":     {testSecret, otherPayload + "." + signature, expires.Add(-time.Hour), "invalid capability token"},
		"wrong key":            {testSecret + "x", token, expires.Add(-time.Hour), "invalid capability token"},
		"no signature":         {testSecret, payload, expires.Add(-time.Hour), "invalid capability token"},
		"extra part":           {testSecret, "x." + token, expires.Add(-time.Hour), "invalid capability token"},
		"undecodable":          {testSecret, payload + ".!", expires.Add(-time.Hour), "invalid capability token"},
		"empty":                {testSecret, "", expires.Add(-time.Hour), "invalid capability token"},
		"expired at its limit": {testSecret, token, expires, "expired capability token"},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := Verify(test.secret, test.token, test.now); err == nil || err.Error() != test.want || got != (Grant{}) {
				t.Fatalf("Verify=%+v,%v want error %q", got, err, test.want)
			}
		})
	}
}

// A task may end between two whole seconds, and its token must last as long.
func TestTokenLastsUntilAFractionOfASecond(t *testing.T) {
	expires := time.UnixMilli(1794400000900)
	token, err := Mint(testSecret, grant("request"), expires)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Verify(testSecret, token, expires.Add(-time.Millisecond)); err != nil {
		t.Errorf("refused just before its end: %v", err)
	}
	if _, err = Verify(testSecret, token, expires); err == nil {
		t.Error("accepted at its end")
	}
}

func TestMintAndVerify(t *testing.T) {
	expires := time.Now().Add(time.Minute)
	token, err := Mint("secret", grant("request"), expires)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Verify("secret", token, time.Now()); err != nil || got != grant("request") {
		t.Fatalf("Verify=%+v,%v", got, err)
	}
	for _, test := range []struct {
		secret, token string
		now           time.Time
	}{{"bad", token, time.Now()}, {"secret", "bad", time.Now()}, {"secret", token, expires.Add(time.Second)}} {
		if _, err := Verify(test.secret, test.token, test.now); err == nil {
			t.Fatal("invalid capability accepted")
		}
	}
	for name, incomplete := range map[string]struct {
		secret string
		grant  Grant
	}{"secret": {"", grant("request")}, "task type": {"secret", Grant{RequestID: "request"}}, "request ID": {"secret", Grant{TaskType: "answer"}}} {
		if _, err := Mint(incomplete.secret, incomplete.grant, expires); err == nil {
			t.Fatalf("minted without a %s", name)
		}
	}
}

func FuzzVerify(f *testing.F) {
	valid, err := Mint("secret", grant("request"), time.Unix(2_000_000_000, 0))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(valid)
	f.Add("not-a-capability")
	f.Fuzz(func(t *testing.T, token string) {
		got, err := Verify("secret", token, time.Unix(1_900_000_000, 0))
		if err == nil && (got.RequestID == "" || got.TaskType == "") {
			t.Fatal("accepted capability names no task or no type")
		}
	})
}
