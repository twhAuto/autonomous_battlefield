// Serves frozen decision contexts and accepts plan submissions after validation, closing
// a decision after repeated invalid plans.

package decision

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
)

// Repository is what the AI gateway may do with the decisions that models work on. It is
// intentionally unable to mutate battle state, or a decision itself.
type Repository interface {
	GetDecision(context.Context, string) (ai.DecisionRecord, error)
	// SubmitDecisionPlan stores a valid plan as the model's answer, unless the decision is closed.
	SubmitDecisionPlan(context.Context, ai.PlanSubmission) (ai.SubmissionResult, error)
	// RejectDecisionPlan counts an invalid plan and returns true when that closed the decision.
	RejectDecisionPlan(ctx context.Context, requestID string) (bool, error)
	// RecordDecisionContextServed notes when the model first read its context.
	RecordDecisionContextServed(ctx context.Context, requestID string) error
}

type Service struct{ repository Repository }

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) GetContext(ctx context.Context, requestID string) (ai.DecisionContext, error) {
	record, err := s.repository.GetDecision(ctx, requestID)
	if err != nil {
		return ai.DecisionContext{}, err
	}
	if err := s.repository.RecordDecisionContextServed(ctx, requestID); err != nil {
		slog.WarnContext(ctx, "decision_context_timing_failed", "request_id", requestID, "error", err)
	}
	return record.Observation, nil
}

// SubmitPlan checks the persisted decision and its legal choices before writing
// a plan; validation rejection is returned in the result rather than as an error.
func (s *Service) SubmitPlan(ctx context.Context, submission ai.PlanSubmission) (ai.SubmissionResult, error) {
	record, err := s.repository.GetDecision(ctx, submission.RequestID)
	if err != nil {
		return ai.SubmissionResult{}, err
	}
	if record.Status == "failed" || record.Status == "fallback" {
		return ai.SubmissionResult{Status: "failed", Errors: []ai.ValidationIssue{{Field: "requestId", Code: "terminal", Message: "Decision is closed. Stop submitting."}}}, nil
	}
	issues := ValidateSubmission(record, submission)
	if len(issues) == 0 {
		return s.repository.SubmitDecisionPlan(ctx, submission)
	}
	closed, err := s.repository.RejectDecisionPlan(ctx, submission.RequestID)
	if err != nil {
		return ai.SubmissionResult{}, err
	}
	if !closed {
		return ai.SubmissionResult{Status: "rejected", Errors: issues}, nil
	}
	return ai.SubmissionResult{Status: "failed", Errors: []ai.ValidationIssue{{Field: "plan", Code: "validation_limit", Message: "Three invalid submissions. Decision closed; stop submitting."}}}, nil
}

// ObservationHash fingerprints the decision context while excluding its request
// ID and hash field, so those bookkeeping fields do not change the fingerprint.
func ObservationHash(context ai.DecisionContext) (string, error) {
	copy := context
	copy.RequestID = ""
	copy.ObservationHash = ""
	payload, err := json.Marshal(copy)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(payload)
	return hex.EncodeToString(hash[:]), nil
}
