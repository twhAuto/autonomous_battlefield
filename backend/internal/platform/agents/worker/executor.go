// Claims compatible tasks from the AI gateway within the configured concurrency limit.

// Package worker runs the model agent's tasks. cmd/agent runs it both in the cluster (API
// profiles) and on the CLI host (subscription CLI profiles). It claims tasks from the AI
// gateway's dispatch API, runs each through the matching runner, and reports how the run
// ended. It treats every task type alike.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/profile"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
)

const bearerPrefix = "Bearer "

var errTransientClaim = errors.New("transient agent claim failure")

// TaskTypes maps the name of each task type that the worker runs to what a claim of that
// type asks of the model. The service that creates the tasks supplies them.
type TaskTypes map[string]func(agents.Claim) (agents.Task, error)

type Executor struct {
	TaskTypes                TaskTypes
	PolicyPolling            bool
	MCPURL, Secret, WorkerID string
	Profiles                 *profile.Registry
	PollInterval, ClaimWait  time.Duration
	Concurrency              int
	Client                   *http.Client
	RunnerFactory            func(agents.ModelProfile) (agents.Runner, error)
	Logger                   *slog.Logger
	ready                    atomic.Bool
	// slots guards draining and active: a claim starts only while not draining, so
	// once Drain returns, active only falls and reaching zero means the worker is idle.
	slots    sync.Mutex
	draining bool
	active   int
}

func (e *Executor) Ready() bool { return e.ready.Load() }

// Status is the worker's drain state: whether it has stopped claiming, how many claims
// or tasks are still in progress, and its configured concurrency. Profiles lists
// the profile IDs it claims work for, and Unavailable the reason each other configured
// profile cannot run here, so a launcher advertises only what this worker serves.
type Status struct {
	Draining    bool              `json:"draining"`
	Active      int               `json:"active"`
	Concurrency int               `json:"concurrency"`
	Profiles    []string          `json:"profiles"`
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

func (e *Executor) Status() Status {
	profiles, unavailable := e.profileAvailability()
	e.slots.Lock()
	defer e.slots.Unlock()
	return Status{Draining: e.draining, Active: e.active, Concurrency: e.Concurrency, Profiles: profiles, Unavailable: unavailable}
}

// profileAvailability splits the configured profiles into those this worker executes
// and the reasons the others cannot run.
func (e *Executor) profileAvailability() ([]string, map[string]string) {
	served := []string{}
	if e.Profiles == nil {
		return served, nil
	}
	var unavailable map[string]string
	for _, profile := range e.Profiles.List() {
		if profile.Available {
			served = append(served, profile.ID)
			continue
		}
		if unavailable == nil {
			unavailable = map[string]string{}
		}
		unavailable[profile.ID] = profile.UnavailableReason
	}
	return served, unavailable
}

// Drain stops new claims. Claims and tasks already in progress finish normally,
// so an operator can restart the worker once Status reports no active work.
func (e *Executor) Drain() {
	e.setDraining(true)
}

// Resume undoes Drain, for example when an upgrade is abandoned.
func (e *Executor) Resume() {
	e.setDraining(false)
}

func (e *Executor) setDraining(draining bool) {
	e.slots.Lock()
	changed := e.draining != draining
	e.draining = draining
	e.slots.Unlock()
	if changed {
		e.logger().Info("agent_worker_draining", "worker_id", e.WorkerID, "draining", draining)
	}
}

// acquire reserves a slot for one claim and the task it may return.
func (e *Executor) acquire() bool {
	e.slots.Lock()
	defer e.slots.Unlock()
	if e.draining {
		return false
	}
	e.active++
	return true
}

func (e *Executor) release() {
	e.slots.Lock()
	e.active--
	e.slots.Unlock()
}

// serviceURL resolves a path of the dispatch API on the AI gateway that serves the
// configured /mcp endpoint.
func (e *Executor) serviceURL(path string) string {
	return strings.TrimSuffix(strings.TrimRight(e.MCPURL, "/"), "/mcp") + path
}

func (e *Executor) Run(ctx context.Context) error {
	if e.Concurrency < 1 {
		return errors.New("agent concurrency must be at least one")
	}
	if len(e.TaskTypes) == 0 {
		return errors.New("agent task types are required")
	}
	if e.Client == nil {
		e.Client = tracing.HTTPClient(nil)
	}
	if e.Profiles == nil {
		return errors.New("agent profile registry is required")
	}
	if e.PollInterval <= 0 {
		e.PollInterval = time.Second
	}
	if e.ClaimWait <= 0 {
		e.ClaimWait = 5 * time.Second
	}
	profileIDs, unavailable := e.profileAvailability()
	logger := e.logger()
	for id, reason := range unavailable {
		logger.WarnContext(ctx, "agent_profile_unavailable", "worker_id", e.WorkerID, "profile_id", id, "reason", reason)
	}
	logger.InfoContext(ctx, "agent_worker_ready", "worker_id", e.WorkerID, "concurrency", e.Concurrency, "profile_ids", profileIDs)
	e.ready.Store(true)
	defer func() {
		e.ready.Store(false)
		logger.Info("agent_worker_stopped", "worker_id", e.WorkerID)
	}()
	group, groupContext := errgroup.WithContext(ctx)
	for range e.Concurrency {
		group.Go(func() error { return e.runClaimLoop(groupContext, profileIDs) })
	}
	return group.Wait()
}

func (e *Executor) runClaimLoop(ctx context.Context, profileIDs []string) error {
	for ctx.Err() == nil {
		if len(profileIDs) == 0 || !e.acquire() {
			if !waitFor(ctx, e.PollInterval) {
				return nil
			}
			continue
		}
		err := e.claimAndRun(ctx, profileIDs)
		e.release()
		if err != nil {
			return err
		}
	}
	return nil
}

func (e *Executor) claimAndRun(ctx context.Context, profileIDs []string) error {
	claim, ok, err := e.claim(ctx, profileIDs)
	if err != nil {
		return e.handleClaimError(ctx, err)
	}
	if !ok {
		return nil
	}
	e.logger().InfoContext(ctx, "agent_task_claimed", "worker_id", e.WorkerID, "request_id", claim.RequestID, "task_type", claim.TaskType, "profile_id", claim.ProfileID)
	// Each claim loop owns one concurrency slot, so a claimed task always runs at once
	// instead of waiting behind another.
	e.runTask(ctx, claim)
	return nil
}

func (e *Executor) handleClaimError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	e.logger().ErrorContext(ctx, "agent_task_claim_failed", "worker_id", e.WorkerID, "error", err)
	if !errors.Is(err, errTransientClaim) {
		return err
	}
	waitFor(ctx, e.PollInterval)
	return nil
}

func waitFor(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (e *Executor) claim(ctx context.Context, profileIDs []string) (agents.Claim, bool, error) {
	payload, _ := json.Marshal(agents.ClaimRequest{
		ProtocolVersion: agents.ProtocolVersion, WorkerID: e.WorkerID, ProfileIDs: profileIDs,
		TaskTypes: slices.Sorted(maps.Keys(e.TaskTypes)), WaitSeconds: max(1, min(20, int(e.ClaimWait.Seconds()))),
	})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.serviceURL("/internal/agent/claim"), bytes.NewReader(payload))
	if err != nil {
		return agents.Claim{}, false, err
	}
	request.Header.Set("Authorization", bearerPrefix+e.Secret)
	response, err := e.Client.Do(request)
	if err != nil {
		return agents.Claim{}, false, fmt.Errorf("%w: %w", errTransientClaim, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNoContent {
		return agents.Claim{}, false, nil
	}
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
		return agents.Claim{}, false, fmt.Errorf("%w: HTTP %d", errTransientClaim, response.StatusCode)
	}
	if response.StatusCode/100 != 2 {
		return agents.Claim{}, false, fmt.Errorf("agent claim status %d", response.StatusCode)
	}
	var claim agents.Claim
	err = json.NewDecoder(response.Body).Decode(&claim)
	return claim, err == nil, err
}

func (e *Executor) logger() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.Default()
}
