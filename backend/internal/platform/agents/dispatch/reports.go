// Records how a worker's run ended.

package dispatch

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

func (s *Server) handleFinish(w http.ResponseWriter, r *http.Request) {
	var request agents.FinishRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&request) != nil || request.RequestID == "" || request.TaskType == "" {
		http.Error(w, invalidRequestMessage, http.StatusBadRequest)
		return
	}
	queue := s.config.Tasks
	if request.TaskType == s.config.DecisionType {
		queue = s.config.Decisions
	}
	logger := s.config.Logger.With("request_id", request.RequestID, "task_type", request.TaskType)
	record, err := queue.Finish(r.Context(), request.RequestID, tasks.Report{Category: request.Category, Model: request.Model, Usage: request.Usage, Metadata: request.Metadata})
	if errors.Is(err, tasks.ErrNotFound) {
		http.Error(w, "no such running task", http.StatusNotFound)
		return
	}
	if err != nil {
		logger.ErrorContext(r.Context(), "agent_task_finish_failed", "error_category", request.Category, "error", err)
		http.Error(w, "finish failed", http.StatusInternalServerError)
		return
	}
	response := agents.FinishResponse{Accepted: record.Status == tasks.StatusSucceeded, ErrorCategory: record.ErrorCategory}
	level := slog.LevelInfo
	if !response.Accepted {
		level = slog.LevelWarn
	}
	logger.Log(r.Context(), level, "agent_task_finished", "accepted", response.Accepted, "error_category", response.ErrorCategory,
		"runner_outcome", safeMetadataString(request.Metadata, "runnerOutcome"), "input_tokens", request.Usage.InputTokens,
		"output_tokens", request.Usage.OutputTokens, "provider_requests", request.Usage.Requests)
	_ = json.NewEncoder(w).Encode(response)
}

func safeMetadataString(metadata map[string]any, key string) string {
	value, _ := metadata[key].(string)
	if len(value) > 128 {
		return value[:128]
	}
	return value
}
