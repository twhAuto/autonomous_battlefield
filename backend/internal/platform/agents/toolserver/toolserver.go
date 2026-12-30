// Package toolserver is the one address where models reach their tools. The capability
// token decides what a session sees: only the tools of its task's type, for its own task.
package toolserver

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
)

const bearerPrefix = "Bearer "

type requestIDKey struct{}

type Config struct {
	// Secret verifies the capability tokens.
	Secret string
	// AllowedOrigins are the browser origins that may connect. A request without one may.
	AllowedOrigins []string
	// Tools serves the tools of each task type.
	Tools map[string]func() *mcp.Server
}

// Handler is the only authentication path for the tools that models call.
func Handler(config Config) http.Handler {
	origins := make([]string, 0, len(config.AllowedOrigins))
	for _, origin := range config.AllowedOrigins {
		origins = append(origins, strings.TrimSpace(origin))
	}
	transports := make(map[string]http.Handler, len(config.Tools))
	for taskType, tools := range config.Tools {
		transports[taskType] = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return tools() }, &mcp.StreamableHTTPOptions{
			Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 64 << 10, PropagateRequestCancellation: true,
		})
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && !slices.Contains(origins, origin) {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
		token, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), bearerPrefix)
		if !ok {
			http.Error(w, "missing capability", http.StatusUnauthorized)
			return
		}
		grant, err := capability.Verify(config.Secret, strings.TrimSpace(token), time.Now())
		transport := transports[grant.TaskType]
		if err != nil || transport == nil {
			http.Error(w, "invalid capability", http.StatusUnauthorized)
			return
		}
		transport.ServeHTTP(w, r.WithContext(ContextWithRequest(r.Context(), grant.RequestID)))
	})
}

// ContextWithRequest scopes a tool call to one task.
func ContextWithRequest(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, requestID)
}

// RequestID is the task that a tool call may work on, or empty outside a tool call.
func RequestID(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDKey{}).(string)
	return requestID
}

// Authorize refuses a tool call that names another task than its token.
func Authorize(ctx context.Context, requestID string) error {
	if authorized := RequestID(ctx); authorized == "" || requestID != authorized {
		return errors.New("request is outside this capability scope")
	}
	return nil
}
