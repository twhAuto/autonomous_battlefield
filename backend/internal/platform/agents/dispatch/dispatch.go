// Defines the job queues behind the dispatch API, its routes, and how workers authenticate.

// Package dispatch is the API that hands jobs to agent workers. It authenticates workers
// with their shared secret, leases them jobs, mints each job's capability token, and
// records failures and usage. It is plain JSON over HTTP, not MCP. What a job is about
// stays with the queue that supplies it.
package dispatch

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

const (
	bearerPrefix          = "Bearer "
	invalidRequestMessage = "invalid request"
)

// ErrNoJob means that a queue holds no job the worker can run.
var ErrNoJob = errors.New("no job available")

// Worker is who claims a job and what it can run.
type Worker struct {
	ID         string
	ProfileIDs []string
	// APIModelSelection marks a worker that runs the model options an API job froze. A
	// worker without it may lease only CLI jobs.
	APIModelSelection bool
	Lease             time.Duration
}

// Job is one leased job.
type Job struct {
	RequestID string
	// ExpiresAt ends the lease and the job's capability token.
	ExpiresAt time.Time
	// Claim is what the worker receives besides the request ID, the deadline and the token.
	Claim map[string]any
	// LogAttributes describe the job in the log entry of its claim.
	LogAttributes []any
}

// DecisionQueue holds jobs that workers wait for and report on with their usage or a failure.
type DecisionQueue interface {
	// Claim leases the next job the worker can run, or returns ErrNoJob.
	Claim(context.Context, Worker) (Job, error)
	Fail(ctx context.Context, requestID, category string, usage agents.Usage, metadata map[string]any) error
	// Accepted tells whether the job has an accepted answer. Without one its usage is refused.
	Accepted(ctx context.Context, requestID string) (bool, error)
	RecordUsage(ctx context.Context, requestID string, usage agents.Usage, metadata map[string]any) error
}

// GenerationQueue holds jobs that workers take when no decision is ready and report on once.
type GenerationQueue interface {
	// Claim leases the next job the worker can run, or returns ErrNoJob.
	Claim(context.Context, Worker) (Job, error)
	// Finish records a job's outcome. It returns false for a job that is already closed.
	Finish(ctx context.Context, requestID, category string, usage agents.Usage, metadata map[string]any) (bool, error)
}

// DecisionJobs is the job type a worker gets when it names none.
type DecisionJobs struct {
	Name  string
	Queue DecisionQueue
}

type GenerationJobs struct {
	Name string
	// TokenPrefix precedes the request ID in the capability token, so that the tools of one
	// job type refuse the tokens of the other.
	TokenPrefix string
	Queue       GenerationQueue
}

type Config struct {
	// CapabilitySecret signs the tokens that models use. WorkerSecret authenticates workers
	// and must differ from it.
	CapabilitySecret, WorkerSecret string
	// Enabled is the operator's switch, which workers read before they claim work.
	Enabled     func(context.Context) (bool, error)
	Decisions   DecisionJobs
	Generations GenerationJobs
	Logger      *slog.Logger
}

type Server struct {
	config  Config
	wakeups *wakeups
}

func New(config Config) (*Server, error) {
	if config.Enabled == nil || config.Decisions.Name == "" || config.Decisions.Queue == nil ||
		config.Generations.Name == "" || config.Generations.TokenPrefix == "" || config.Generations.Queue == nil {
		return nil, errors.New("dispatch needs the operator's switch and both job types")
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &Server{config: config, wakeups: newWakeups()}, nil
}

// Handler serves the routes that workers call. None of them shows a job's context.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /enabled":            s.handleEnabled,
		"POST /claim":             s.handleClaim,
		"POST /fail":              s.handleFailure,
		"POST /usage":             s.handleUsage,
		"POST /generation-finish": s.handleGenerationFinish,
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
