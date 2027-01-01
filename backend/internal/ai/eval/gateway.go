// Runs the production tool server on a loopback port for one decision, which it holds in
// memory instead of PostgreSQL.

package eval

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/mcpserver"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
)

// decisionGateway serves only the tools that models call, never the API for workers.
type decisionGateway struct {
	repository *memoryRepository
	server     *http.Server
	url        string
	secret     string
}

func startGateway(observation ai.DecisionContext, runtime string, logger *slog.Logger) (*decisionGateway, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	repository := &memoryRepository{record: ai.DecisionRecord{
		ID: observation.RequestID, FactionID: observation.FactionID, Version: 1, TargetTick: observation.TargetTick, Status: "running",
		Runtime: runtime, Observation: observation, ProviderMetadata: map[string]any{},
	}}
	secret := rand.Text()
	server := &http.Server{Handler: mcpserver.NewWithLogger(repository, secret, nil, logger).Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	return &decisionGateway{repository: repository, server: server, url: "http://" + listener.Addr().String(), secret: secret}, nil
}

func (g *decisionGateway) close() { _ = g.server.Close() }

// session is what a worker hands a runner for the gateway's decision.
func (g *decisionGateway) session(profile agents.ModelProfile, expiresAt time.Time) agents.Session {
	observation := g.repository.record.Observation
	token, _ := capability.Mint(g.secret, capability.Grant{TaskType: jobs.DecisionType, RequestID: observation.RequestID}, expiresAt)
	return agents.Session{
		Task: jobs.DecisionTask(ai.DecisionRequest{
			RequestID: observation.RequestID, FactionName: observation.FactionName, Background: observation.Background, Doctrine: observation.Doctrine,
		}),
		RequestID:       observation.RequestID,
		MCPURL:          g.url,
		CapabilityToken: token,
		Profile:         profile,
	}
}

// memoryRepository answers as the PostgreSQL repository of battle decisions does.
type memoryRepository struct {
	mu                 sync.Mutex
	record             ai.DecisionRecord
	acceptedKey        string
	submissions        int
	validationFailures int
}

func (r *memoryRepository) GetDecision(_ context.Context, id string) (ai.DecisionRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id != r.record.ID {
		return ai.DecisionRecord{}, ai.ErrDecisionNotFound
	}
	return r.record, nil
}

func (r *memoryRepository) SubmitDecisionPlan(_ context.Context, s ai.PlanSubmission) (ai.SubmissionResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.submissions++
	if r.record.Status == "running" {
		r.record.Status, r.record.ResolvedPlan, r.acceptedKey = "accepted", &s.Plan, s.IdempotencyKey
	} else if r.record.Status != "accepted" || s.IdempotencyKey != r.acceptedKey {
		return ai.SubmissionResult{
			Status: r.record.Status, Errors: []ai.ValidationIssue{{Field: "expectedVersion", Code: "conflict", Message: "decision was already resolved or changed"}},
		}, nil
	}
	return ai.SubmissionResult{Accepted: true, Status: "accepted"}, nil
}

func (r *memoryRepository) RejectDecisionPlan(context.Context, string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.submissions++
	r.validationFailures++
	if r.record.Status != "running" || r.validationFailures < ai.InvalidSubmissionLimit {
		return false, nil
	}
	r.record.Status, r.record.ErrorCategory = "failed", "validation_limit"
	return true, nil
}

func (r *memoryRepository) RecordDecisionContextServed(context.Context, string) error { return nil }

// acceptedPlan is the decision's plan, or nil while it has none.
func (r *memoryRepository) acceptedPlan() *controller.PlanProposal {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.record.ResolvedPlan
}

// strategyFingerprint identifies a plan's tactics. Its name and rationale do not define them.
func strategyFingerprint(plan controller.PlanProposal) string {
	plan.Name, plan.Rationale = "", ""
	payload, _ := json.Marshal(plan)
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
