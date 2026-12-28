// Leases jobs to workers: request checks, the order of the queues, and long polling.

package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
)

type claimRequest struct {
	SelectionVersion int `json:"selectionVersion"`
	// APIModelSelection marks a worker that runs frozen API model options. Older
	// workers omit it and lease only CLI decisions, which they already run correctly.
	APIModelSelection bool     `json:"apiModelSelection"`
	JobTypes          []string `json:"jobTypes"`
	WorkerID          string   `json:"workerId"`
	LeaseSeconds      int      `json:"leaseSeconds"`
	WaitSeconds       int      `json:"waitSeconds"`
	ProfileIDs        []string `json:"profileIds"`
}

func (s *Server) handleClaim(w http.ResponseWriter, r *http.Request) {
	request, ok := s.decodeClaimRequest(w, r)
	if !ok {
		return
	}
	job, tokenPrefix, err := s.claim(r.Context(), request)
	if errors.Is(err, ErrNoJob) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		s.config.Logger.ErrorContext(r.Context(), "decision_claim_failed", "worker_id", request.WorkerID, "error", err)
		http.Error(w, "claim failed", http.StatusInternalServerError)
		return
	}
	s.writeClaim(w, job, tokenPrefix)
}

func (s *Server) decodeClaimRequest(w http.ResponseWriter, r *http.Request) (claimRequest, bool) {
	var request claimRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request) != nil ||
		request.WorkerID == "" || len(request.ProfileIDs) == 0 || len(request.ProfileIDs) > 32 ||
		request.WaitSeconds < 0 || request.WaitSeconds > 20 || len(request.JobTypes) > 2 {
		http.Error(w, invalidRequestMessage, http.StatusBadRequest)
		return request, false
	}
	for _, jobType := range request.JobTypes {
		if jobType != s.config.Decisions.Name && jobType != s.config.Generations.Name {
			http.Error(w, invalidRequestMessage, http.StatusBadRequest)
			return request, false
		}
	}
	if request.SelectionVersion != 1 {
		http.Error(w, "worker upgrade required: model selection protocol 1", http.StatusConflict)
		return request, false
	}
	request.LeaseSeconds = max(1, min(300, request.LeaseSeconds))
	request.ProfileIDs = normalizedProfileIDs(request.ProfileIDs)
	if len(request.ProfileIDs) == 0 {
		http.Error(w, invalidRequestMessage, http.StatusBadRequest)
		return request, false
	}
	return request, true
}

func normalizedProfileIDs(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || len(value) > 128 || slices.Contains(result, value) {
			continue
		}
		result = append(result, value)
	}
	return result
}

// claim leases a job of a type the request names, and returns the prefix of its token.
// Decisions come first.
func (s *Server) claim(ctx context.Context, request claimRequest) (Job, string, error) {
	worker := Worker{ID: request.WorkerID, ProfileIDs: request.ProfileIDs, APIModelSelection: request.APIModelSelection, Lease: time.Duration(request.LeaseSeconds) * time.Second}
	wait := time.Duration(request.WaitSeconds) * time.Second
	if !slices.Contains(request.JobTypes, s.config.Generations.Name) {
		job, err := s.claimDecision(ctx, worker, wait)
		return job, "", err
	}
	decisions := slices.Contains(request.JobTypes, s.config.Decisions.Name)
	if decisions {
		if job, err := s.claimDecision(ctx, worker, 0); !errors.Is(err, ErrNoJob) {
			return job, "", err
		}
	}
	// Look for a generation job before the long poll. Claiming one after a full long poll
	// risks leasing it after the HTTP response deadline has elapsed.
	if job, err := s.config.Generations.Queue.Claim(ctx, worker); !errors.Is(err, ErrNoJob) {
		return job, s.config.Generations.TokenPrefix, err
	}
	if !decisions || wait == 0 {
		return Job{}, "", ErrNoJob
	}
	job, err := s.claimDecision(ctx, worker, wait)
	return job, "", err
}

// claimDecision leases a decision, waiting up to the given time for one to arrive.
func (s *Server) claimDecision(ctx context.Context, worker Worker, wait time.Duration) (Job, error) {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		// Subscribe before querying so a racing notification cannot be missed.
		wakeup := s.wakeups.wait()
		job, err := s.config.Decisions.Queue.Claim(ctx, worker)
		if err == nil {
			s.config.Logger.InfoContext(ctx, "decision_claimed", append([]any{"worker_id", worker.ID, "request_id", job.RequestID}, job.LogAttributes...)...)
			return job, nil
		}
		if !errors.Is(err, ErrNoJob) || wait == 0 {
			return Job{}, err
		}
		select {
		case <-ctx.Done():
			return Job{}, ErrNoJob
		case <-deadline.C:
			return Job{}, ErrNoJob
		case <-wakeup:
		}
	}
}

func (s *Server) writeClaim(w http.ResponseWriter, job Job, tokenPrefix string) {
	if job.ExpiresAt.IsZero() {
		http.Error(w, "missing execution deadline", http.StatusServiceUnavailable)
		return
	}
	token, err := capability.Mint(s.config.CapabilitySecret, tokenPrefix+job.RequestID, job.ExpiresAt)
	if err != nil {
		http.Error(w, "capability unavailable", http.StatusServiceUnavailable)
		return
	}
	claim := map[string]any{}
	maps.Copy(claim, job.Claim)
	claim["requestId"], claim["executionDeadline"], claim["capabilityToken"] = job.RequestID, job.ExpiresAt, token
	_ = json.NewEncoder(w).Encode(claim)
}

// NotifyDecisionAvailable wakes long-polling claim requests. The notification
// is advisory: every awakened worker still atomically claims the durable row.
func (s *Server) NotifyDecisionAvailable() { s.wakeups.notify() }

type wakeups struct {
	mu      sync.Mutex
	pending chan struct{}
}

func newWakeups() *wakeups {
	return &wakeups{pending: make(chan struct{})}
}

func (w *wakeups) wait() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pending
}

func (w *wakeups) notify() {
	w.mu.Lock()
	close(w.pending)
	w.pending = make(chan struct{})
	w.mu.Unlock()
}
