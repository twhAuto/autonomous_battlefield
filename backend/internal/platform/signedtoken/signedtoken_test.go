// Checks signing and verification, including rejection of altered and malformed tokens.

package signedtoken

import (
	"strings"
	"testing"
)

func TestSignAndVerify(t *testing.T) {
	for _, payload := range []string{"payload", "dotted.payload.1794400000", ""} {
		token := Sign("secret", payload)
		if !strings.HasPrefix(token, payload+".") {
			t.Fatalf("Sign(%q)=%q does not start with the payload", payload, token)
		}
		if got, ok := Verify("secret", token); !ok || got != payload {
			t.Fatalf("Verify(%q)=%q,%t", token, got, ok)
		}
	}
}

func TestVerifyRejects(t *testing.T) {
	token := Sign("secret", "payload")
	encoded := strings.TrimPrefix(token, "payload.")
	for name, test := range map[string]struct{ secret, token string }{
		"empty token":         {"secret", ""},
		"no separator":        {"secret", "payload"},
		"empty signature":     {"secret", "payload."},
		"undecodable":         {"secret", "payload.!"},
		"truncated signature": {"secret", token[:len(token)-4]},
		"altered payload":     {"secret", "Payload." + encoded},
		"added payload part":  {"secret", "x." + token},
		"wrong secret":        {"other", token},
	} {
		t.Run(name, func(t *testing.T) {
			if payload, ok := Verify(test.secret, test.token); ok || payload != "" {
				t.Fatalf("Verify=%q,%t", payload, ok)
			}
		})
	}
}
