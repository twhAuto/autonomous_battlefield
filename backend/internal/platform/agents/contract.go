// Defines what a worker and the AI gateway say to each other: one claim call and one finish
// call, the same for every task type.

package agents

import (
	"encoding/json"
	"time"
)

// ProtocolVersion changes when a worker of an earlier release could no longer run what it
// claims. The gateway refuses a worker that names another version.
const ProtocolVersion = 2

// ClaimRequest asks for the next task the worker can run.
type ClaimRequest struct {
	ProtocolVersion int      `json:"protocolVersion"`
	WorkerID        string   `json:"workerId"`
	TaskTypes       []string `json:"taskTypes"`
	ProfileIDs      []string `json:"profileIds"`
	// WaitSeconds is how long the gateway may hold the call until a task arrives.
	WaitSeconds int `json:"waitSeconds"`
}

// Claim is a task that a worker must now run.
type Claim struct {
	RequestID string `json:"requestId"`
	TaskType  string `json:"taskType"`
	// CapabilityToken opens the tools of the task's type, for this task, until
	// ExecutionDeadline.
	CapabilityToken   string    `json:"capabilityToken"`
	ExecutionDeadline time.Time `json:"executionDeadline"`
	ProfileID         string    `json:"profileId"`
	// ModelIdentifier and ReasoningEffort are the choice the task froze. Both are empty when
	// the profile's configured model runs.
	ModelIdentifier string `json:"modelIdentifier,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
	// Input is what the task's creator tells the worker. Only the task type can read it.
	Input       json.RawMessage `json:"input,omitempty"`
	Traceparent string          `json:"traceparent,omitempty"`
	Tracestate  string          `json:"tracestate,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	ClaimedAt   *time.Time      `json:"claimedAt,omitempty"`
}

// FinishRequest ends a run, whether it went well or not.
type FinishRequest struct {
	RequestID string `json:"requestId"`
	TaskType  string `json:"taskType"`
	// Category names the failure. It is empty after a run that ended well.
	Category string         `json:"category"`
	Model    string         `json:"model"`
	Usage    Usage          `json:"usage"`
	Metadata map[string]any `json:"metadata"`
}

// FinishResponse is what became of the task. A run that ended well without an accepted
// answer still failed, and ErrorCategory says so.
type FinishResponse struct {
	Accepted      bool   `json:"accepted"`
	ErrorCategory string `json:"errorCategory,omitempty"`
}
