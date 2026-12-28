// Records what became of a job: a runner's failure, a decision's usage, or the end of a
// generation job.

package dispatch

import (
	"encoding/json"
	"net/http"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

type report struct {
	RequestID string         `json:"requestId"`
	Category  string         `json:"category"`
	Usage     agents.Usage   `json:"usage"`
	Metadata  map[string]any `json:"metadata"`
}

func decodeReport(w http.ResponseWriter, r *http.Request, maxBytes int64) (report, bool) {
	var value report
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes)).Decode(&value) != nil {
		http.Error(w, invalidRequestMessage, http.StatusBadRequest)
		return value, false
	}
	return value, true
}

func decodeDecisionReport(w http.ResponseWriter, r *http.Request) (report, bool) {
	value, ok := decodeReport(w, r, 16<<10)
	if ok && value.RequestID == "" {
		http.Error(w, invalidRequestMessage, http.StatusBadRequest)
		return value, false
	}
	return value, ok
}

func (s *Server) handleFailure(w http.ResponseWriter, r *http.Request) {
	value, ok := decodeDecisionReport(w, r)
	if !ok {
		return
	}
	if err := s.config.Decisions.Queue.Fail(r.Context(), value.RequestID, value.Category, value.Usage, value.Metadata); err != nil {
		s.config.Logger.ErrorContext(r.Context(), "decision_failure_update_failed", "request_id", value.RequestID, "error_category", value.Category, "error", err)
		http.Error(w, "failure update failed", http.StatusInternalServerError)
		return
	}
	s.config.Logger.WarnContext(r.Context(), "decision_runner_failed", "request_id", value.RequestID, "error_category", value.Category,
		"runner_outcome", safeMetadataString(value.Metadata, "runnerOutcome"), "input_tokens", value.Usage.InputTokens,
		"output_tokens", value.Usage.OutputTokens, "provider_requests", value.Usage.Requests)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	value, ok := decodeDecisionReport(w, r)
	if !ok {
		return
	}
	accepted, err := s.config.Decisions.Queue.Accepted(r.Context(), value.RequestID)
	if err != nil {
		http.Error(w, "decision lookup failed", http.StatusInternalServerError)
		return
	}
	if !accepted {
		http.Error(w, "decision has no accepted plan", http.StatusConflict)
		return
	}
	if err := s.config.Decisions.Queue.RecordUsage(r.Context(), value.RequestID, value.Usage, value.Metadata); err != nil {
		s.config.Logger.ErrorContext(r.Context(), "decision_usage_update_failed", "request_id", value.RequestID, "error", err)
		http.Error(w, "usage update failed", http.StatusInternalServerError)
		return
	}
	s.config.Logger.InfoContext(r.Context(), "decision_usage_recorded", "request_id", value.RequestID,
		"input_tokens", value.Usage.InputTokens, "output_tokens", value.Usage.OutputTokens, "provider_requests", value.Usage.Requests)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGenerationFinish(w http.ResponseWriter, r *http.Request) {
	value, ok := decodeReport(w, r, 64<<10)
	if !ok {
		return
	}
	finished, err := s.config.Generations.Queue.Finish(r.Context(), value.RequestID, value.Category, value.Usage, value.Metadata)
	if err != nil {
		http.Error(w, "generation report failed", http.StatusInternalServerError)
		return
	}
	if !finished {
		http.Error(w, "generation closed", http.StatusConflict)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func safeMetadataString(metadata map[string]any, key string) string {
	value, _ := metadata[key].(string)
	if len(value) > 128 {
		return value[:128]
	}
	return value
}
