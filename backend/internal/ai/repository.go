// Defines what the engine asks for when it opens a decision, and the errors and outcomes
// that the engine and the AI gateway share.

package ai

import (
	"errors"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
)

var ErrDecisionNotFound = errors.New("decision not found")

// CategoryBattleStopped is the error category of a decision whose battle ended, or restarted,
// before there was a plan for it.
const CategoryBattleStopped = "battle_stopped"

type CreateDecisionParams struct {
	ReasoningEffort   string `json:"reasoningEffort,omitempty" yaml:"reasoningEffort,omitempty"`
	ID                string
	BattleID          string
	Attempt           int
	FactionID         string
	TargetTick        uint64
	ControllerType    string
	ProfileID         string
	Provider          string
	Runtime           string
	ModelIdentifier   string
	PromptVersion     string
	ToolSchemaVersion string
	Observation       DecisionContext
	ObservationHash   string
	Traceparent       string
	Tracestate        string
	// Plan is what a scripted controller decided. Without one a model is asked.
	Plan *controller.PlanProposal
	// Timeout is how long the model may take, and how long the engine waits for it.
	Timeout time.Duration
}
