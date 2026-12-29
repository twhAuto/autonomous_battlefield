// Pins the local session cookie's token format and the tokens it rejects.

package authn

import (
	"strings"
	"testing"
	"time"
)

func sessionTokenManager(secret string, now time.Time) *Manager {
	manager := NewManager(Config{Enabled: true, SessionSecret: secret})
	manager.now = func() time.Time { return now }
	return manager
}

// Browsers keep signed-in cookies across deployments, so the format is fixed.
func TestSessionTokenKeepsFormat(t *testing.T) {
	expires := time.Unix(1794400000, 0)
	manager := sessionTokenManager("demo-secret-not-real-0123456789abcdef", expires.Add(-time.Hour))
	want := "YWRtaW4.1794400000." + "Ykg-_ScSLhg5X3-w7QKilxMMPKq1w2UIdyqsufKA7EY"
	if got := manager.createToken(Actor{ID: "admin"}, expires); got != want {
		t.Fatalf("createToken=%q want %q", got, want)
	}
	if actor, ok := manager.parseToken(want); !ok || actor.ID != "admin" || actor.Role != Admin {
		t.Fatalf("parseToken=%+v,%t", actor, ok)
	}
}

func TestSessionTokenRejections(t *testing.T) {
	expires := time.Unix(1794400000, 0)
	const secret = "demo-secret-not-real-0123456789abcdef"
	valid := sessionTokenManager(secret, expires).createToken(Actor{ID: "admin"}, expires)
	later := sessionTokenManager(secret, expires).createToken(Actor{ID: "admin"}, expires.Add(time.Hour))
	payload, signature := valid[:strings.LastIndex(valid, ".")], valid[strings.LastIndex(valid, ".")+1:]
	laterPayload := later[:strings.LastIndex(later, ".")]
	before := expires.Add(-time.Hour)
	for name, test := range map[string]struct {
		secret, token string
		now           time.Time
	}{
		"tampered expiry":      {secret, laterPayload + "." + signature, before},
		"wrong key":            {secret + "x", valid, before},
		"no signature":         {secret, payload, before},
		"extra part":           {secret, "x." + valid, before},
		"undecodable":          {secret, payload + ".!", before},
		"empty":                {secret, "", before},
		"expired at its limit": {secret, valid, expires},
		"no actor":             {secret, sessionTokenManager(secret, expires).createToken(Actor{}, expires), before},
	} {
		t.Run(name, func(t *testing.T) {
			if actor, ok := sessionTokenManager(test.secret, test.now).parseToken(test.token); ok {
				t.Fatalf("accepted %q as %+v", test.token, actor)
			}
		})
	}
}
