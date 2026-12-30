// Hands tasks to workers: request checks, the order of the queues, and long polling.

package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

// maxNames bounds the task types and the profiles that one claim may name.
const maxNames = 32

func (s *Server) handleClaim(w http.ResponseWriter, r *http.Request) {
	worker, wait, ok := decodeClaimRequest(w, r)
	if !ok {
		return
	}
	record, err := s.claim(r.Context(), worker, wait)
	if errors.Is(err, tasks.ErrNone) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		s.config.Logger.ErrorContext(r.Context(), "agent_task_claim_failed", "worker_id", worker.ID, "error", err)
		http.Error(w, "claim failed", http.StatusInternalServerError)
		return
	}
	s.config.Logger.InfoContext(r.Context(), "agent_task_claimed", "worker_id", worker.ID, "request_id", record.ID, "task_type", record.Type,
		"profile_id", record.ProfileID, "runtime", record.Runtime)
	s.writeClaim(w, record)
}

func decodeClaimRequest(w http.ResponseWriter, r *http.Request) (tasks.Worker, time.Duration, bool) {
	var request agents.ClaimRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request) != nil {
		http.Error(w, invalidRequestMessage, http.StatusBadRequest)
		return tasks.Worker{}, 0, false
	}
	if request.ProtocolVersion != agents.ProtocolVersion {
		http.Error(w, fmt.Sprintf("worker upgrade required: task protocol %d", agents.ProtocolVersion), http.StatusConflict)
		return tasks.Worker{}, 0, false
	}
	worker := tasks.Worker{ID: request.WorkerID, Types: normalizedNames(request.TaskTypes), ProfileIDs: normalizedNames(request.ProfileIDs)}
	if worker.ID == "" || len(worker.Types) == 0 || len(worker.ProfileIDs) == 0 || request.WaitSeconds < 0 || request.WaitSeconds > 20 {
		http.Error(w, invalidRequestMessage, http.StatusBadRequest)
		return tasks.Worker{}, 0, false
	}
	return worker, time.Duration(request.WaitSeconds) * time.Second, true
}

// normalizedNames drops blank, overlong and repeated names. Too many names give none.
func normalizedNames(values []string) []string {
	if len(values) > maxNames {
		return nil
	}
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

// claim starts a task, waiting up to the given time for one to arrive.
func (s *Server) claim(ctx context.Context, worker tasks.Worker, wait time.Duration) (tasks.Record, error) {
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	for {
		// Subscribe before querying so a racing notification cannot be missed.
		wakeup := s.wakeups.wait()
		record, err := s.next(ctx, worker)
		if !errors.Is(err, tasks.ErrNone) || wait == 0 {
			return record, err
		}
		select {
		case <-ctx.Done():
			return tasks.Record{}, tasks.ErrNone
		case <-deadline.C:
			return tasks.Record{}, tasks.ErrNone
		case <-wakeup:
		}
	}
}

func (s *Server) next(ctx context.Context, worker tasks.Worker) (tasks.Record, error) {
	if slices.Contains(worker.Types, s.config.DecisionType) {
		if record, err := s.config.Decisions.Claim(ctx, worker); !errors.Is(err, tasks.ErrNone) {
			return record, err
		}
	}
	return s.config.Tasks.Claim(ctx, worker)
}

func (s *Server) writeClaim(w http.ResponseWriter, record tasks.Record) {
	if record.ExpiresAt.IsZero() {
		http.Error(w, "missing execution deadline", http.StatusServiceUnavailable)
		return
	}
	token, err := capability.Mint(s.config.CapabilitySecret, capability.Grant{TaskType: record.Type, RequestID: record.ID}, record.ExpiresAt)
	if err != nil {
		http.Error(w, "capability unavailable", http.StatusServiceUnavailable)
		return
	}
	_ = json.NewEncoder(w).Encode(agents.Claim{
		RequestID: record.ID, TaskType: record.Type, CapabilityToken: token, ExecutionDeadline: record.ExpiresAt,
		ProfileID: record.ProfileID, ModelIdentifier: record.ModelIdentifier, ReasoningEffort: record.ReasoningEffort, Input: record.Input,
		Traceparent: record.Traceparent, Tracestate: record.Tracestate, CreatedAt: record.CreatedAt, ClaimedAt: record.ClaimedAt,
	})
}

// NotifyTaskReady wakes the claims that wait for a task. The notification is advisory:
// every awakened worker still claims the stored task atomically.
func (s *Server) NotifyTaskReady() { s.wakeups.notify() }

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
