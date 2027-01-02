// Defines the task queue behind the dispatch API, its routes, and how workers authenticate.

// Package dispatch is the API that hands tasks to agent workers. Each place where workers run
// has a secret of its own, which decides the tasks they can reach. The package claims tasks for
// them, mints each task's capability token, and records how each run ended. It is plain JSON
// over HTTP, not MCP. It treats every task type alike and holds no list of them.
package dispatch

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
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
	// Finish records the end of a run and returns the task as it is afterwards. A task of
	// another runtime counts as not found.
	Finish(ctx context.Context, requestID, runtime string, report tasks.Report) (tasks.Record, error)
}

// Placement is a place where workers run, such as the cluster or the host of the CLIs.
type Placement struct {
	// Runtime is that of the tasks its workers claim and report on. They reach no others,
	// whatever profiles they name.
	Runtime string
	// Secrets authenticate its workers. A second one keeps workers running while the secret
	// is replaced.
	Secrets []string
}

type Config struct {
	// CapabilitySecret signs the tokens that models use.
	CapabilitySecret string
	// Placements name every worker secret. All secrets, this one included, must differ.
	Placements []Placement
	// Enabled is the operator's switch, which workers read before they claim work.
	Enabled func(context.Context) (bool, error)
	Tasks   Queue
	Logger  *slog.Logger
}

type Server struct {
	config  Config
	wakeups *wakeups
}

func New(config Config) (*Server, error) {
	if config.Enabled == nil || config.Tasks == nil {
		return nil, errors.New("dispatch needs the operator's switch and a task queue")
	}
	if err := validateSecrets(config); err != nil {
		return nil, err
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &Server{config: config, wakeups: newWakeups()}, nil
}

// validateSecrets refuses a secret that would let its holder in as somebody else.
func validateSecrets(config Config) error {
	known := map[string]bool{"": true, config.CapabilitySecret: true}
	count := 0
	for _, placement := range config.Placements {
		if placement.Runtime == "" {
			return errors.New("a worker placement needs a runtime")
		}
		for _, secret := range placement.Secrets {
			if known[secret] {
				return fmt.Errorf("a secret of the %s workers is empty or already in use", placement.Runtime)
			}
			known[secret] = true
			count++
		}
	}
	if count == 0 {
		return errors.New("dispatch needs a worker secret")
	}
	return nil
}

// workerHandler serves a request of a worker whose secret gives it this runtime.
type workerHandler func(w http.ResponseWriter, r *http.Request, runtime string)

// RegisterRoutes adds the routes that workers call. None of them shows what a model is given.
func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	for pattern, handler := range map[string]workerHandler{
		"GET /internal/agent/enabled": s.handleEnabled,
		"POST /internal/agent/claim":  s.handleClaim,
		"POST /internal/agent/finish": s.handleFinish,
	} {
		mux.HandleFunc(pattern, s.authenticated(handler))
	}
}

func (s *Server) handleEnabled(w http.ResponseWriter, r *http.Request, _ string) {
	enabled, err := s.config.Enabled(r.Context())
	if err != nil || !enabled {
		http.Error(w, "AI disabled", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authenticated(next workerHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		runtime, ok := s.workerRuntime(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r, runtime)
	}
}

// workerRuntime returns the runtime that the request's secret gives. It compares with every
// secret, so that the time it takes does not tell which one came close.
func (s *Server) workerRuntime(request *http.Request) (runtime string, ok bool) {
	provided := []byte(strings.TrimSpace(request.Header.Get("Authorization")))
	for _, placement := range s.config.Placements {
		for _, secret := range placement.Secrets {
			if subtle.ConstantTimeCompare(provided, []byte(bearerPrefix+secret)) == 1 {
				runtime, ok = placement.Runtime, true
			}
		}
	}
	return runtime, ok
}
