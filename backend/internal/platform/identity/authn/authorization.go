package authn

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
)

type Role string

const (
	Player      Role = "player"
	CI          Role = "ci"
	Tester      Role = "tester"
	Admin       Role = "admin"
	LegacyOwner      = "legacy-admin"
	// Guest is anyone signed in through the guest Access application: read-only and
	// never mapped from an email.
	Guest Role = "guest"
)

const permissionDeniedMessage = "permission denied"

var ErrForbidden = errors.New(permissionDeniedMessage)

// WithActor is for trusted authentication adapters and tests, never client input.
func WithActor(ctx context.Context, actor Actor) context.Context {
	if observe, ok := ctx.Value(actorObserverKey{}).(func(Actor)); ok {
		observe(actor)
	}
	return context.WithValue(ctx, actorContextKey{}, actor)
}

type actorObserverKey struct{}

// WithActorObserver lets outer request logging observe an identity established
// by inner authentication middleware without trusting client identity headers.
func WithActorObserver(ctx context.Context, observe func(Actor)) context.Context {
	return context.WithValue(ctx, actorObserverKey{}, observe)
}
func (a Actor) CanInspect() bool { return a.Role == Admin || a.Role == Tester }

// CanView reports a signed-in person, Guests included; service identities read nothing.
func (a Actor) CanView() bool { return a.Role == Guest || a.Role == Player || a.CanInspect() }
func (a Actor) CanManage(owner string) bool {
	return a.Role != CI && a.Role != Guest && a.ID != "" && (a.Role == Admin || a.ID == owner)
}
func Owner(ctx context.Context) string {
	a, ok := ActorFromContext(ctx)
	if !ok {
		return LegacyOwner
	}
	return a.ID
}

// GameplayOnly reports a Player or Guest, who receive redacted gameplay responses.
func GameplayOnly(ctx context.Context) bool {
	a, ok := ActorFromContext(ctx)
	return ok && (a.Role == Player || a.Role == Guest)
}
func AuthorizeOwner(ctx context.Context, owner string) error {
	a, ok := ActorFromContext(ctx)
	if !ok || !a.CanManage(owner) {
		return ErrForbidden
	}
	return nil
}

// BrowserProtection uses configured origins, never a client-controlled Host header. Each
// configured origin, such as the guest hostname, is accepted; requests from it still
// carry only that hostname's Access identity. No origin disables the check.
func BrowserProtection(origins []string, next http.Handler) http.Handler {
	// An unset origin must never match a request that sends no Origin header.
	origins = slices.DeleteFunc(slices.Clone(origins), func(origin string) bool { return origin == "" })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(origins) > 0 && strings.HasPrefix(r.URL.Path, "/v1/") && r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
			if !slices.Contains(origins, r.Header.Get("Origin")) {
				apierror.Write(w, r, http.StatusForbidden, "origin not permitted")
				return
			}
			if r.ContentLength != 0 && strings.Split(r.Header.Get("Content-Type"), ";")[0] != "application/json" {
				apierror.Write(w, r, http.StatusUnsupportedMediaType, "JSON required")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Permission is the access level a route requires.
type Permission string

const (
	// PermissionView admits guests and anyone who can play.
	PermissionView Permission = "view"
	// PermissionPlay admits players and anyone who can inspect.
	PermissionPlay Permission = "play"
	// PermissionInspect admits testers and administrators.
	PermissionInspect Permission = "inspect"
	// PermissionAdmin admits administrators only.
	PermissionAdmin Permission = "admin"
)

// permits reports whether a holds permission. Each level admits every role above it.
func permits(permission Permission, a Actor) bool {
	switch permission {
	case PermissionView:
		return a.CanView()
	case PermissionPlay:
		return a.Role == Player || a.CanInspect()
	case PermissionInspect:
		return a.CanInspect()
	case PermissionAdmin:
		return a.Role == Admin
	default:
		return false
	}
}

// Permit checks a registered route. An unassigned permission always denies access.
func Permit(permission Permission, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, ok := ActorFromContext(r.Context())
		if !ok {
			apierror.Write(w, r, 401, "authentication required")
			return
		}
		if !permits(permission, a) {
			apierror.Write(w, r, 403, permissionDeniedMessage)
			return
		}
		next(w, r)
	}
}

// Route is one public API route and every access decision made about it.
type Route struct {
	// Pattern is "METHOD /path" as registered on the router.
	Pattern string
	// Permission is required by Policy.Authorize. Identity routes, under /v1/auth/, leave
	// it empty: they establish or describe identity, so Authorize passes their paths
	// through.
	Permission Permission
	// Public routes are served without authentication.
	Public bool
	// CI routes are the only ones the CI service identity may call. CI matches the
	// exact method and path, so these patterns must not contain wildcards.
	CI bool
}

// identityPrefix holds the routes that sign people in and out or describe them.
const identityPrefix = "/v1/auth/"

// Policy enforces an application's complete table of public API routes. Authorize denies
// any /v1 request that matches no route, and RequireAuthentication admits only public
// routes without an identity, so an empty table admits nothing.
type Policy struct {
	routes []Route
	// Identity and public routes are matched by path for every method, so another method
	// on the same path reaches the handler and receives its method-not-allowed response.
	publicPaths, identityPaths map[string]bool
	ciPatterns                 map[string]bool
}

// NewPolicy panics on a malformed table, as http.ServeMux does for a bad pattern, because
// one could skip the permission check: the table is code, so the process must not start.
// Whether each permission is the right one is for the application's tests to check.
func NewPolicy(routes []Route) *Policy {
	policy := &Policy{routes: slices.Clone(routes), publicPaths: map[string]bool{}, identityPaths: map[string]bool{}, ciPatterns: map[string]bool{}}
	seen := map[string]bool{}
	for _, route := range policy.routes {
		if mistake := route.mistake(); mistake != "" {
			panic("authn: route " + strconv.Quote(route.Pattern) + ": " + mistake)
		}
		if seen[route.Pattern] {
			panic("authn: route " + strconv.Quote(route.Pattern) + ": listed twice")
		}
		seen[route.Pattern] = true
		_, path, _ := strings.Cut(route.Pattern, " ")
		if route.Public {
			policy.publicPaths[path] = true
		}
		if route.Permission == "" {
			policy.identityPaths[path] = true
		}
		if route.CI {
			policy.ciPatterns[route.Pattern] = true
		}
	}
	return policy
}

// mistake describes what is wrong with the route, or "" when it is valid.
func (route Route) mistake() string {
	method, path, ok := strings.Cut(route.Pattern, " ")
	switch {
	case !ok || method == "" || !strings.HasPrefix(path, "/v1/"):
		return `the pattern must be "METHOD /v1/..."`
	case route.Permission == "" && !strings.HasPrefix(path, identityPrefix):
		return "only " + identityPrefix + " routes may omit a permission"
	case route.Public && route.Permission != "":
		return "a public route cannot also require a permission"
	case route.CI && strings.ContainsAny(path, "{}"):
		return "a CI route must be a literal path"
	default:
		return ""
	}
}

// Authorize enforces the table's permissions. Unlisted /v1 routes deny.
func (p *Policy) Authorize(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	for _, route := range p.routes {
		if route.Permission != "" {
			mux.HandleFunc(route.Pattern, Permit(route.Permission, next.ServeHTTP))
		}
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { apierror.Write(w, r, 403, permissionDeniedMessage) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if actor, ok := ActorFromContext(r.Context()); ok && actor.Role == CI {
			if p.ciPatterns[r.Method+" "+r.URL.Path] {
				next.ServeHTTP(w, r)
			} else {
				apierror.Write(w, r, http.StatusForbidden, permissionDeniedMessage)
			}
			return
		}
		if p.identityPaths[r.URL.Path] || !strings.HasPrefix(r.URL.Path, "/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
