// Defines the task queues behind the dispatch API, its routes, and how workers authenticate.

// Package dispatch is the API that hands tasks to agent workers. It authenticates workers
// with their shared secret, claims tasks for them, mints each task's capability token, and
// records how each run ended. It is plain JSON over HTTP, not MCP. It treats every task type
// alike and holds no list of them.
package dispatch

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

const (
	bearerPrefix          = "Bearer "
	invalidRequestMessage = "invalid request"
)

// Queue holds tasks that workers claim and report on once.
type Queue interface {
	// Claim starts the next task the worker can run, or returns tasks.ErrNone.
	Claim(context.Context, tasks.Worker) (tasks.Record, error)
	// Finish records the end of a run and returns the task as it is afterwards.
	Finish(ctx context.Context, requestID string, report tasks.Report) (tasks.Record, error)
}

type Config struct {
	// CapabilitySecret signs the tokens that models use. WorkerSecret authenticates workers
	// and must differ from it.
	CapabilitySecret, WorkerSecret string
	// Enabled is the operator's switch, which workers read before they claim work.
	Enabled func(context.Context) (bool, error)
	Tasks   Queue
	// Decisions holds the tasks of DecisionType, which have a queue of their own. Workers
	// that run the type get them first.
	Decisions    Queue
	DecisionType string
	Logger       *slog.Logger
}

type Server struct {
	config  Config
	wakeups *wakeups
}

func New(config Config) (*Server, error) {
	if config.Enabled == nil || config.Tasks == nil || config.Decisions == nil || config.DecisionType == "" {
		return nil, errors.New("dispatch needs the operator's switch and both task queues")
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &Server{config: config, wakeups: newWakeups()}, nil
}

// Handler serves the routes that workers call. None of them shows what a model is given.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /enabled": s.handleEnabled,
		"POST /claim":  s.handleClaim,
		"POST /finish": s.handleFinish,
	} {
		mux.HandleFunc(pattern, s.authenticated(handler))
	}
	return mux
}

func (s *Server) handleEnabled(w http.ResponseWriter, r *http.Request) {
	enabled, err := s.config.Enabled(r.Context())
	if err != nil || !enabled {
		http.Error(w, "AI disabled", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authenticated(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.workerAuthorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) workerAuthorized(request *http.Request) bool {
	if s.config.WorkerSecret == "" || s.config.WorkerSecret == s.config.CapabilitySecret {
		return false
	}
	provided := []byte(strings.TrimSpace(request.Header.Get("Authorization")))
	expected := []byte(bearerPrefix + s.config.WorkerSecret)
	return subtle.ConstantTimeCompare(provided, expected) == 1
}
