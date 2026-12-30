// Package jobs describes this game's two agent task types: deciding a battle turn and
// writing a faction background. It says what each asks of a model.
package jobs

import (
	"encoding/json"
	"errors"

	"go.opentelemetry.io/otel/attribute"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/agentview"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/prompts"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/generation"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

const (
	DecisionType   = "battle_decision"
	BackgroundType = generation.TaskType
)

// DecisionPriority puts decisions before backgrounds, which have the lowest priority, 0. A
// battle stands still until its decision is made.
const DecisionPriority = 10

// DecisionInput is what the worker is told about a battle decision besides its request ID.
// The model reads the battlefield itself with a tool.
type DecisionInput struct {
	BattleID    string `json:"battleId"`
	Attempt     int    `json:"attempt"`
	FactionID   string `json:"factionId"`
	TargetTick  uint64 `json:"targetTick"`
	FactionName string `json:"factionName"`
	Background  string `json:"background"`
	Doctrine    string `json:"doctrine"`
}

// Decision builds the task of a claimed battle decision.
func Decision(claim agents.Claim) (agents.Task, error) {
	var input DecisionInput
	if err := json.Unmarshal(claim.Input, &input); err != nil {
		return agents.Task{}, err
	}
	task := DecisionTask(ai.DecisionRequest{RequestID: claim.RequestID, FactionName: input.FactionName, Background: input.Background, Doctrine: input.Doctrine})
	task.TraceAttributes = []attribute.KeyValue{
		attribute.String("langfuse.session.id", input.BattleID),
		attribute.String("langfuse.trace.metadata.battle_id", input.BattleID),
		attribute.String("langfuse.trace.metadata.faction_id", input.FactionID),
		attribute.Int64("langfuse.trace.metadata.target_tick", int64(input.TargetTick)),
		attribute.Int("langfuse.trace.metadata.attempt", input.Attempt),
	}
	return task, nil
}

// DecisionTask asks the model for one battle plan.
func DecisionTask(request ai.DecisionRequest) agents.Task {
	return agents.Task{
		SystemPrompt:  prompts.System,
		FirstMessage:  func(inline json.RawMessage) agents.Message { return prompts.DecisionMessage(request, inline) },
		Tools:         []string{"get_decision_context", "submit_strategy_plan", "get_unit_details"},
		ContextTool:   "get_decision_context",
		SubmitTool:    "submit_strategy_plan",
		InlineContext: true,
		CheckContext:  checkDecisionContext,
		TrimContext:   func(payload json.RawMessage) json.RawMessage { return agentview.WithoutIdentity(request, payload) },
		PromptVersion: prompts.Version,
		ToolSchema:    ai.ToolSchema,
	}
}

// checkDecisionContext requires the tick and version that a plan must name. It reads only
// those, because the context's tables are compacted.
func checkDecisionContext(payload json.RawMessage) error {
	var result struct {
		Context struct {
			TargetTick      uint64 `json:"targetTick"`
			Opening         bool   `json:"opening"`
			ExpectedVersion int64  `json:"expectedVersion"`
		} `json:"context"`
	}
	if json.Unmarshal(payload, &result) != nil || (result.Context.TargetTick == 0 && !result.Context.Opening) || result.Context.ExpectedVersion < 1 {
		return errors.New("invalid decision context metadata")
	}
	return nil
}

// Background builds the task of a claimed background request.
func Background(claim agents.Claim) (agents.Task, error) {
	return BackgroundTask(claim.RequestID), nil
}

// BackgroundTask asks the model for one faction background, a short text that needs few
// turns. The model always reads the draft with a tool call, unless its runtime cannot.
func BackgroundTask(requestID string) agents.Task {
	return agents.Task{
		SystemPrompt: prompts.GenerationSystem,
		FirstMessage: func(inline json.RawMessage) agents.Message {
			return agents.Message{Role: "user", Content: prompts.Generation(requestID, inline)}
		},
		Tools:           []string{"get_background_context", "submit_faction_background"},
		ContextTool:     "get_background_context",
		SubmitTool:      "submit_faction_background",
		PromptVersion:   prompts.GenerationVersion,
		ToolSchema:      ai.ToolSchema,
		MaxSteps:        3,
		MaxOutputTokens: 1200,
	}
}
