// Package agents holds the general parts of handing work to language models: what is said
// to a model and what comes back, the operator's model profiles, and in its subpackages the
// model providers, CLI isolation and the tokens that limit a session to its own job. It
// knows nothing about the game, which test/boundaries enforces.
package agents

import (
	"context"
	"encoding/json"
)

type ModelTurnRequest struct {
	SystemPrompt string
	Messages     []Message
	Tools        []ToolDefinition
	MaxTokens    int
}

type ModelTurnResult struct {
	Text      string
	ToolCalls []ToolCall
	Usage     Usage
	// Model is the model the provider reports having run, when its response names one.
	Model string
	// ProviderContent is the whole turn in the provider's own format, for providers
	// whose later requests must repeat it unchanged, such as Claude thinking blocks.
	ProviderContent json.RawMessage
}

// Message is one entry in a provider-neutral conversation. Role is "user",
// "assistant" or "tool". An assistant message carries any text and the tool calls it
// requested, plus the turn's ProviderContent when its provider returned one; a tool
// message answers one call, identified by ToolCallID and Name, with the result in
// Content. CacheBoundaries are increasing byte offsets in Content, each ending a
// prefix that later decisions send unchanged, which a provider with explicit prompt
// caching marks.
type Message struct {
	Role            string          `json:"role"`
	Content         string          `json:"content"`
	ToolCalls       []ToolCall      `json:"toolCalls,omitempty"`
	ToolCallID      string          `json:"toolCallId,omitempty"`
	Name            string          `json:"name,omitempty"`
	ProviderContent json.RawMessage `json:"providerContent,omitempty"`
	CacheBoundaries []int           `json:"-"`
}

type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	// Signature is opaque provider state, such as a Gemini thought signature, that
	// must be sent back with the call in later requests of the same conversation.
	Signature string `json:"signature,omitempty"`
}

type Usage struct {
	// Scope identifies whether usage is summed API calls or a CLI session envelope.
	Scope          string `json:"scope,omitempty" yaml:"scope,omitempty"`
	TokensReported bool   `json:"tokensReported,omitempty" yaml:"tokensReported,omitempty"`
	// CachedInputTokens were read from the provider's prompt cache and
	// CacheWriteInputTokens written to it. InputTokens includes both.
	CachedInputTokens     *int64 `json:"cachedInputTokens,omitempty" yaml:"cachedInputTokens,omitempty"`
	CacheWriteInputTokens *int64 `json:"cacheWriteInputTokens,omitempty" yaml:"cacheWriteInputTokens,omitempty"`
	ReasoningOutputTokens *int64 `json:"reasoningOutputTokens,omitempty" yaml:"reasoningOutputTokens,omitempty"`
	ModelCalls            *int64 `json:"modelCalls,omitempty" yaml:"modelCalls,omitempty"`
	CLIInvocations        int64  `json:"cliInvocations,omitempty" yaml:"cliInvocations,omitempty"`

	InputTokens  int64 `json:"inputTokens,omitempty" yaml:"inputTokens,omitempty"`
	OutputTokens int64 `json:"outputTokens,omitempty" yaml:"outputTokens,omitempty"`
	Requests     int64 `json:"requests,omitempty" yaml:"requests,omitempty"`
}

// TurnProvider is the narrow extension point for APIs whose tool loop is
// driven by the shared agent runner.
type TurnProvider interface {
	NextTurn(context.Context, ModelTurnRequest) (ModelTurnResult, error)
}
