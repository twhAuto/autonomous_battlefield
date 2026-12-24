// Package signedtoken signs short text payloads with HMAC-SHA256 and verifies them. A
// token is the payload, a dot, and the unpadded base64url signature; the payload is
// readable by its holder. Callers own the payload's encoding, expiry and error values.
package signedtoken

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// Sign returns payload with its signature appended.
func Sign(secret, payload string) string {
	return payload + "." + base64.RawURLEncoding.EncodeToString(signature(secret, payload))
}

// Verify returns the payload of a token that secret signed. The signature is the part
// after the last dot, so a payload may contain dots. The comparison is constant-time.
func Verify(secret, token string) (string, bool) {
	separator := strings.LastIndexByte(token, '.')
	if separator < 0 {
		return "", false
	}
	payload := token[:separator]
	provided, err := base64.RawURLEncoding.DecodeString(token[separator+1:])
	if err != nil || !hmac.Equal(provided, signature(secret, payload)) {
		return "", false
	}
	return payload, true
}

func signature(secret, payload string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	return mac.Sum(nil)
}
