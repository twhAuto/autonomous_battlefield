// Implements configured administrator login, signed session cookies, actor context, and
// protection of application API routes.

package authn

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/signedtoken"
)

// ModeCloudflare selects authentication through verified Cloudflare Access JWTs.
const ModeCloudflare = "cloudflare"

const sessionCookieName = "battlefield_session"

type Config struct {
	ResolveMember func(context.Context, string) Role
	Mode          string
	Origin        string
	Issuer        string
	Audience      string
	// GuestAudience and GuestOrigin identify the guest Access application. Both are
	// empty unless guests are enabled; every token for that audience is a Guest.
	GuestAudience string
	GuestOrigin   string
	CIClientID    string
	Roles         map[string]Role
	Enabled       bool
	Username      string
	Password      string
	SessionSecret string
	SessionTTL    time.Duration
	CookieSecure  bool
	// People records an Admin, Tester or Player each time their session is read and
	// returns their display name. It is never called for Guests or service identities.
	People func(context.Context, Actor) (string, error)
}

type Actor struct {
	ID    string `json:"id"`
	Email string `json:"email,omitempty"`
	Role  Role   `json:"role"`
}

type actorContextKey struct{}

func ActorFromContext(ctx context.Context) (Actor, bool) {
	actor, ok := ctx.Value(actorContextKey{}).(Actor)
	return actor, ok
}

type Authenticator interface {
	Authenticate(*http.Request) (Actor, bool)
}

type Manager struct {
	config     Config
	cloudflare *Cloudflare
	now        func() time.Time
}

func NewManager(config Config) *Manager {
	if config.Mode == ModeCloudflare {
		config.Enabled = true
	}
	return &Manager{
		config: config,
		now:    time.Now,
		cloudflare: &Cloudflare{
			Issuer:        config.Issuer,
			Audience:      config.Audience,
			GuestAudience: config.GuestAudience,
			Roles:         config.Roles,
			CIClientID:    config.CIClientID,
			ResolveMember: config.ResolveMember,
		},
	}
}

func (m *Manager) Enabled() bool {
	return m.config.Enabled
}

// Ready reports whether requests can be authenticated. Only Cloudflare mode waits, for
// its first signing keys; once loaded, a later failed refresh does not make it unready.
func (m *Manager) Ready() bool {
	return m.config.Mode != ModeCloudflare || m.cloudflare.keysLoaded.Load()
}

// Prepare loads what Ready waits for, retrying until it succeeds or ctx ends.
func (m *Manager) Prepare(ctx context.Context) {
	if m.config.Mode == ModeCloudflare {
		m.cloudflare.loadKeys(ctx)
	}
}

func (m *Manager) Authenticate(request *http.Request) (Actor, bool) {
	if m.config.Mode == ModeCloudflare {
		return m.cloudflare.Authenticate(request)
	}
	if !m.config.Enabled {
		return Actor{ID: localDevelopmentActor, Role: Admin}, true
	}
	cookie, err := request.Cookie(sessionCookieName)
	if err != nil {
		return Actor{}, false
	}
	return m.parseToken(cookie.Value)
}

func (m *Manager) credentialsMatch(username, password string) bool {
	if !m.config.Enabled {
		return true
	}
	wantUsername := sha256.Sum256([]byte(m.config.Username))
	gotUsername := sha256.Sum256([]byte(username))
	wantPassword := sha256.Sum256([]byte(m.config.Password))
	gotPassword := sha256.Sum256([]byte(password))
	usernameMatches := subtle.ConstantTimeCompare(wantUsername[:], gotUsername[:])
	passwordMatches := subtle.ConstantTimeCompare(wantPassword[:], gotPassword[:])
	return usernameMatches&passwordMatches == 1
}

func (m *Manager) setSessionCookie(response http.ResponseWriter, actor Actor) {
	expires := m.now().Add(m.config.SessionTTL)
	http.SetCookie(response, &http.Cookie{
		Name:     sessionCookieName,
		Value:    m.createToken(actor, expires),
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(m.config.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   m.config.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (m *Manager) clearSessionCookie(response http.ResponseWriter) {
	http.SetCookie(response, &http.Cookie{
		Name:     sessionCookieName,
		Path:     "/",
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   m.config.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (m *Manager) createToken(actor Actor, expires time.Time) string {
	encodedActor := base64.RawURLEncoding.EncodeToString([]byte(actor.ID))
	return signedtoken.Sign(m.config.SessionSecret, encodedActor+"."+strconv.FormatInt(expires.Unix(), 10))
}

func (m *Manager) parseToken(token string) (Actor, bool) {
	payload, ok := signedtoken.Verify(m.config.SessionSecret, token)
	parts := strings.Split(payload, ".")
	if !ok || len(parts) != 2 {
		return Actor{}, false
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || !m.now().Before(time.Unix(expires, 0)) {
		return Actor{}, false
	}
	actorID, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(actorID) == 0 {
		return Actor{}, false
	}
	return Actor{ID: string(actorID), Role: Admin}, true
}

type Routes struct {
	manager *Manager
}

const (
	cacheControlHeader = "Cache-Control"
	noStoreDirective   = "no-store"
)

func NewRoutes(manager *Manager) *Routes {
	return &Routes{manager: manager}
}

func (r *Routes) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/auth/login", r.login)
	mux.HandleFunc("GET /v1/auth/session", r.session)
	mux.HandleFunc("POST /v1/auth/logout", r.logout)
}

func (r *Routes) login(response http.ResponseWriter, request *http.Request) {
	if r.manager.config.Mode == ModeCloudflare {
		// Access owns sign-in in this mode, so the local login route does not exist.
		apierror.Write(response, request, http.StatusNotFound, "route not found")
		return
	}
	request.Body = http.MaxBytesReader(response, request.Body, 4096)
	var credentials struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	decoder := json.NewDecoder(request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&credentials); err != nil {
		apierror.Write(response, request, http.StatusBadRequest, "invalid login request")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		apierror.Write(response, request, http.StatusBadRequest, "invalid login request")
		return
	}
	if !r.manager.credentialsMatch(credentials.Username, credentials.Password) {
		response.Header().Set(cacheControlHeader, noStoreDirective)
		apierror.Write(response, request, http.StatusUnauthorized, "invalid username or password")
		return
	}
	actor := Actor{ID: r.manager.config.Username, Role: Admin}
	if !r.manager.Enabled() {
		actor.ID = localDevelopmentActor
	}
	r.manager.setSessionCookie(response, actor)
	response.Header().Set(cacheControlHeader, noStoreDirective)
	response.WriteHeader(http.StatusNoContent)
}

func (r *Routes) session(response http.ResponseWriter, request *http.Request) {
	actor, ok := r.manager.Authenticate(request)
	response.Header().Set(cacheControlHeader, noStoreDirective)
	response.Header().Set("Content-Type", "application/json")
	if !ok {
		response.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(response).Encode(map[string]any{
			"enabled": true, "authenticated": false, "mode": r.manager.config.Mode,
		})
		return
	}
	described, err := r.sessionActor(request.Context(), actor)
	if err != nil {
		apierror.Write(response, request, http.StatusServiceUnavailable, "session could not be loaded")
		return
	}
	_ = json.NewEncoder(response).Encode(map[string]any{
		"enabled":       r.manager.Enabled(),
		"authenticated": true,
		"actor":         described,
		"mode":          r.manager.config.Mode,
		"capabilities": map[string]bool{
			"inspect": actor.CanInspect(),
			"admin":   actor.Role == Admin,
			"members": actor.Role == Admin && r.manager.config.Mode == ModeCloudflare && r.manager.config.ResolveMember != nil,
		},
	})
}

// sessionActorBody is the session's description of its caller.
type sessionActorBody struct {
	Actor
	DisplayName string `json:"displayName,omitempty"`
}

// sessionActor adds the display name of anyone who can own something.
func (r *Routes) sessionActor(ctx context.Context, actor Actor) (sessionActorBody, error) {
	body := sessionActorBody{Actor: actor}
	if r.manager.config.People == nil || actor.Role == Guest || actor.Role == CI {
		return body, nil
	}
	name, err := r.manager.config.People(ctx, actor)
	body.DisplayName = name
	return body, err
}

func (r *Routes) logout(response http.ResponseWriter, _ *http.Request) {
	if r.manager.config.Mode == ModeCloudflare {
		response.Header().Set("Content-Type", "application/json")
		response.Header().Set(cacheControlHeader, noStoreDirective)
		_ = json.NewEncoder(response).Encode(map[string]string{"logoutUrl": "/cdn-cgi/access/logout"})
		return
	}
	r.manager.clearSessionCookie(response)
	response.Header().Set(cacheControlHeader, noStoreDirective)
	response.WriteHeader(http.StatusNoContent)
}

// RequireAuthentication attaches the verified actor to every /v1 request and refuses one
// without an identity, except on the policy's public routes. When sign-in is not enabled,
// every request acts as the local administrator.
func (p *Policy) RequireAuthentication(enabled bool, authenticator Authenticator, next http.Handler) http.Handler {
	if !enabled {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(WithActor(r.Context(), Actor{ID: localDevelopmentActor, Role: Admin})))
		})
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		if !strings.HasPrefix(request.URL.Path, "/v1/") || p.publicPaths[request.URL.Path] {
			next.ServeHTTP(response, request)
			return
		}
		actor, ok := authenticator.Authenticate(request)
		if !ok {
			response.Header().Set(cacheControlHeader, noStoreDirective)
			apierror.Write(response, request, http.StatusUnauthorized, "authentication required")
			return
		}
		next.ServeHTTP(response, request.WithContext(WithActor(request.Context(), actor)))
	})
}

const localDevelopmentActor = "local-development"
