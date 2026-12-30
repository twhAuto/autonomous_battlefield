// Package capability issues and verifies HMAC bearer tokens that let one model session call
// the AI gateway's tools for one task, and only the tools of that task's type, until its
// time ends.
package capability

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/signedtoken"
)

// Grant is what a token opens: one task, with the tools of its type.
type Grant struct {
	TaskType  string `json:"taskType"`
	RequestID string `json:"requestId"`
}

type capabilityClaims struct {
	Grant
	// ExpiresAt is in Unix milliseconds: whole seconds would end a token before its task.
	ExpiresAt int64 `json:"expiresAt"`
}

// Mint signs a token for the grant until expiresAt.
// The token is a bearer credential and must stay out of logs and model context.
func Mint(secret string, grant Grant, expiresAt time.Time) (string, error) {
	if secret == "" || grant.TaskType == "" || grant.RequestID == "" {
		return "", errors.New("capability secret, task type and request ID are required")
	}
	payload, err := json.Marshal(capabilityClaims{Grant: grant, ExpiresAt: expiresAt.UnixMilli()})
	if err != nil {
		return "", err
	}
	return signedtoken.Sign(secret, base64.RawURLEncoding.EncodeToString(payload)), nil
}

// Verify checks the signature and expiry and returns what the token opens; callers must
// still check the task's current state.
func Verify(secret, token string, now time.Time) (Grant, error) {
	encoded, ok := signedtoken.Verify(secret, token)
	if !ok {
		return Grant{}, errors.New("invalid capability token")
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return Grant{}, errors.New("invalid capability token")
	}
	var claims capabilityClaims
	if json.Unmarshal(payload, &claims) != nil || claims.TaskType == "" || claims.RequestID == "" || now.UnixMilli() >= claims.ExpiresAt {
		return Grant{}, errors.New("expired capability token")
	}
	return claims.Grant, nil
}
