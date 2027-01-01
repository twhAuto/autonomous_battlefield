// Checks who may call the game's real routes. How a policy enforces its table is tested in
// authn.

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/catalog"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
	"github.com/twhAuto/autonomous_battlefield/backend/test/apicontract/openapitest"
)

func routeStatus(role authn.Role, method, path string) int {
	request := httptest.NewRequest(method, path, nil)
	request = request.WithContext(authn.WithActor(request.Context(), authn.Actor{ID: "caller", Role: role}))
	response := httptest.NewRecorder()
	authn.NewPolicy(apiRoutes).Authorize(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(response, request)
	return response.Code
}

func TestRoutesAdmitOnlyTheIntendedRoles(t *testing.T) {
	const reached, denied = http.StatusNoContent, http.StatusForbidden
	for _, tt := range []struct {
		role         authn.Role
		method, path string
		want         int
	}{
		{authn.Guest, "GET", "/v1/battles", reached},
		{authn.Guest, "GET", "/v1/battles/b/decisions", reached},
		{authn.Guest, "GET", "/v1/battles/b/decisions/r/context", denied},
		{authn.Guest, "GET", "/v1/battles/allowance", denied},
		{authn.Guest, "GET", "/v1/model-profiles", denied},
		{authn.Guest, "GET", "/v1/faction-background-generations/options", denied},
		{authn.Guest, "POST", "/v1/battles", denied},
		{authn.Guest, "POST", "/v1/battles/b/stop", denied},
		{authn.Guest, "POST", "/v1/factions", denied},
		{authn.Guest, "PUT", "/v1/profile", denied},

		{authn.Player, "GET", "/v1/battles/b/decisions", reached},
		{authn.Player, "GET", "/v1/model-profiles", reached},
		{authn.Player, "POST", "/v1/battles", reached},
		{authn.Player, "POST", "/v1/factions", reached},
		{authn.Player, "PUT", "/v1/profile", reached},
		{authn.Player, "GET", "/v1/battles/b/decisions/r/context", denied},
		{authn.Player, "POST", "/v1/leagues", denied},
		{authn.Player, "GET", "/v1/admin/model-access", denied},
		{authn.Player, "GET", "/v1/admin/members", denied},

		{authn.Tester, "GET", "/v1/battles/b/decisions/r/context", reached},
		{authn.Tester, "POST", "/v1/leagues/l/cancel", denied},
		{authn.Tester, "PUT", "/v1/admin/model-access", denied},
		{authn.Tester, "POST", "/v1/admin/members", denied},

		{authn.Admin, "PUT", "/v1/admin/model-access", reached},
		{authn.Admin, "DELETE", "/v1/admin/members/m", reached},
		{authn.Admin, "POST", "/v1/leagues/l/entrants/e/disqualify", reached},
		{authn.Admin, "GET", "/v1/new-admin-route", denied},

		{authn.CI, "GET", "/v1/auth/session", reached},
		{authn.CI, "GET", "/v1/scenarios", reached},
		{authn.CI, "HEAD", "/v1/scenarios", denied},
		{authn.CI, "GET", "/v1/battles", denied},
		{authn.CI, "POST", "/v1/battles", denied},
		{authn.CI, "GET", "/v1/factions", denied},
		{authn.CI, "GET", "/v1/admin/model-access", denied},
		{authn.CI, "POST", "/v1/auth/login", denied},
		{authn.CI, "POST", "/v1/auth/logout", denied},
	} {
		if got := routeStatus(tt.role, tt.method, tt.path); got != tt.want {
			t.Errorf("%s %s %s = %d, want %d", tt.role, tt.method, tt.path, got, tt.want)
		}
	}
}

// The page asks who is signed in, and signs in, before it has an identity.
func TestSignInRoutesAnswerWithoutAnIdentity(t *testing.T) {
	handler := openapitest.Handler(t, New(appDatabase{}, &catalog.Catalog{}, 10_000, Options{Auth: authn.Config{
		Mode: "local-password", Enabled: true, Username: "admin", Password: "a-long-test-password",
		SessionSecret: "a-test-session-secret-with-32-characters", SessionTTL: time.Hour,
	}}).HTTPHandler())
	for _, tt := range []struct{ method, path, body, want string }{
		{"GET", "/v1/auth/session", "", `"authenticated":false`},
		{"POST", "/v1/auth/login", `{"username":"admin","password":"wrong"}`, "invalid username or password"},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body)))
		if response.Code != http.StatusUnauthorized || !strings.Contains(response.Body.String(), tt.want) {
			t.Errorf("%s %s = %d %s, want the handler's own answer with %q", tt.method, tt.path, response.Code, response.Body, tt.want)
		}
	}
}

// Guests may read what the table opens to them and nothing else, including any route
// added later.
func TestGuestsReachOnlyViewRoutes(t *testing.T) {
	for _, route := range apiRoutes {
		if route.Permission == "" {
			continue
		}
		method, path, _ := strings.Cut(route.Pattern, " ")
		if route.Permission == authn.PermissionView && method != http.MethodGet {
			t.Errorf("%s: a view route must only read", route.Pattern)
		}
		want := http.StatusForbidden
		if route.Permission == authn.PermissionView {
			want = http.StatusNoContent
		}
		if got := routeStatus(authn.Guest, method, strings.NewReplacer("{", "", "}", "").Replace(path)); got != want {
			t.Errorf("%s as a guest = %d, want %d", route.Pattern, got, want)
		}
	}
}
