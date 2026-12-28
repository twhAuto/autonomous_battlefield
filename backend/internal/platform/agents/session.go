package agents

import (
	"context"
	"encoding/json"

	"go.opentelemetry.io/otel/attribute"
)

// Session is one run of a model on one job: what to do, with which model, and the scoped
// access to the job's tools.
type Session struct {
	RequestID       string
	CapabilityToken string
	MCPURL          string
	Profile         ModelProfile
	Task            Task
}

// Task is what a job asks of a model. The service that creates the jobs supplies it, so the
// code that runs models does not know what any job is about.
type Task struct {
	SystemPrompt string
	// FirstMessage returns the first user message. Its argument is the job's context when
	// the message must carry it, or nil when the model reads it with ContextTool.
	FirstMessage func(inline json.RawMessage) Message
	// Tools are all the tools the job's server offers and the model may call.
	Tools []string
	// ContextTool returns the job's context as {"context":{"requestId":...}}.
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
	// TraceAttributes describe the job on its trace.
	TraceAttributes []attribute.KeyValue
}

type Result struct {
	// Accepted means different things per runtime. API runners set it from the submit
	// tool's result, so it means the answer was accepted. CLI runners set it when the CLI
	// ends successfully, which proves nothing about submission; the worker then reports
	// usage, and the gateway rejects that report unless the answer was accepted, which
	// turns the result into plan_not_submitted.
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
