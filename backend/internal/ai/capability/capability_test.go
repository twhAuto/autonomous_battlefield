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

// Tokens already handed to a model session must keep verifying, so the format is fixed.
func TestMintKeepsTokenFormat(t *testing.T) {
	const requestID = "9f2c1e4a-7b3d-5e21-8c4f-1a2b3c4d5e6f"
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"requestId":"` + requestID + `","expiresAt":1794400000}`))
	want := payload + ".oxIrwV_KsmjiBRxAflm1pjO_2kPBN-BguEwtIu6L8JY"
	got, err := Mint(testSecret, requestID, time.Unix(1794400000, 0))
	if err != nil || got != want {
		t.Fatalf("Mint=%q,%v want %q", got, err, want)
	}
}

func TestVerifyReportsWhyATokenIsRejected(t *testing.T) {
	expires := time.Unix(1794400000, 0)
	token, err := Mint(testSecret, "request", expires)
	if err != nil {
		t.Fatal(err)
	}
	other, err := Mint(testSecret, "another-request", expires)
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
			if got, err := Verify(test.secret, test.token, test.now); err == nil || err.Error() != test.want || got != "" {
				t.Fatalf("Verify=%q,%v want error %q", got, err, test.want)
			}
		})
	}
}

func TestMintAndVerify(t *testing.T) {
	expires := time.Now().Add(time.Minute)
	token, err := Mint("secret", "request", expires)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Verify("secret", token, time.Now()); err != nil || got != "request" {
		t.Fatalf("Verify=%q,%v", got, err)
	}
	for _, test := range []struct {
		secret, token string
		now           time.Time
	}{{"bad", token, time.Now()}, {"secret", "bad", time.Now()}, {"secret", token, expires.Add(time.Second)}} {
		if _, err := Verify(test.secret, test.token, test.now); err == nil {
			t.Fatal("invalid capability accepted")
		}
	}
	if _, err := Mint("", "request", expires); err == nil {
		t.Fatal("empty secret accepted")
	}
}

func FuzzVerify(f *testing.F) {
	valid, err := Mint("secret", "request", time.Unix(2_000_000_000, 0))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(valid)
	f.Add("not-a-capability")
	f.Fuzz(func(t *testing.T, token string) {
		requestID, err := Verify("secret", token, time.Unix(1_900_000_000, 0))
		if err == nil && requestID == "" {
			t.Fatal("accepted capability has an empty request ID")
		}
	})
}
