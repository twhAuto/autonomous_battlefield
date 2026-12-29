// Package capability issues and verifies request-scoped HMAC bearer tokens that let one
// model session call the AI gateway's tools for one decision until its lease ends.
package capability

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/signedtoken"
)

type capabilityClaims struct {
	RequestID string `json:"requestId"`
	ExpiresAt int64  `json:"expiresAt"`
}

// Mint signs a token granting access to one request until expiresAt.
// The token is a bearer credential and must stay out of logs and model context.
func Mint(secret, requestID string, expiresAt time.Time) (string, error) {
	if secret == "" || requestID == "" {
		return "", errors.New("capability secret and request ID are required")
	}
	payload, err := json.Marshal(capabilityClaims{RequestID: requestID, ExpiresAt: expiresAt.Unix()})
	if err != nil {
		return "", err
	}
	return signedtoken.Sign(secret, base64.RawURLEncoding.EncodeToString(payload)), nil
}

// Verify checks the signature and expiry and returns the authorized
// request ID; callers must still check the request's current state.
func Verify(secret, token string, now time.Time) (string, error) {
	encoded, ok := signedtoken.Verify(secret, token)
	if !ok {
		return "", errors.New("invalid capability token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("invalid capability token")
	}
	var claims capabilityClaims
	if json.Unmarshal(payload, &claims) != nil || claims.RequestID == "" || now.Unix() >= claims.ExpiresAt {
		return "", errors.New("expired capability token")
	}
	return claims.RequestID, nil
}
