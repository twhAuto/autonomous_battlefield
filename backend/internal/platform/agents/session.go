package agents

import (
	"context"
	"encoding/json"

	"go.opentelemetry.io/otel/attribute"
)

// Session is one run of a model on one task: what to do, with which model, and the scoped
// access to the task's tools.
type Session struct {
	RequestID       string
	CapabilityToken string
	MCPURL          string
	Profile         ModelProfile
	Task            Task
}

// Task is what a task type asks of a model. The service that creates the tasks supplies it,
// so the code that runs models does not know what any task is about.
type Task struct {
	SystemPrompt string
	// FirstMessage returns the first user message. Its argument is the task's context when
	// the message must carry it, or nil when the model reads it with ContextTool.
	FirstMessage func(inline json.RawMessage) Message
	// Tools are all the tools the gateway offers for the type and the model may call.
	Tools []string
	// ContextTool returns the task's context as {"context":{"requestId":...}}.
	ContextTool string
	// SubmitTool takes the model's answer and returns {"accepted":true} when it is valid,
	// which ends the session.
	SubmitTool string
	// InlineContext allows a profile that prefetches to send the context in the first
	// message. A runtime that cannot read it with a tool always gets it there.
	InlineContext bool
	// CheckContext rejects a context that the model must not act on, beyond the request ID,
	// which is always checked. Nil accepts any.
	CheckContext func(json.RawMessage) error
	// TrimContext drops what the first message already says. Nil keeps the context as is.
	TrimContext func(json.RawMessage) json.RawMessage
	// PromptVersion and ToolSchema tell traces and reports what the model was given.
	PromptVersion string
	ToolSchema    string
	// TraceAttributes describe the task on its trace.
	TraceAttributes []attribute.KeyValue
	// MaxSteps and MaxOutputTokens lower the profile's limits. Zero keeps them.
	MaxSteps, MaxOutputTokens int
}

type Result struct {
	// Accepted means different things per runtime. API runners set it from the submit
	// tool's result, so it means the answer was accepted. CLI runners set it when the CLI
	// ends successfully, which proves nothing about submission; the gateway then tells the
	// worker whether the task has an accepted answer.
	Accepted      bool
	ErrorCategory string
	Usage         Usage
	ProviderData  map[string]any
}

// Runner runs a session to its end. The shared API loop and the CLIs, which bring their
// own loop, both implement it.
type Runner interface {
	Run(context.Context, Session) (Result, error)
}
