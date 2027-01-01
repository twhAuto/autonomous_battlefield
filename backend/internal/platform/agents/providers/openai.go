// Adapts neutral model turns and tool schemas to OpenAI requests, then decodes tool calls
// and token usage.

package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

type OpenAI struct {
	APIKey, Model, Endpoint string
	// ReasoningEffort is sent as reasoning.effort; empty uses the model's default.
	ReasoningEffort string
	Client          *http.Client
}

type openAIOutput struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	Content   []struct {
		Type string `json:"type"`
	} `json:"content"`
}

func (p *OpenAI) NextTurn(ctx context.Context, turn agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	tools, err := openAITools(turn.Tools)
	if err != nil {
		return agents.ModelTurnResult{}, err
	}
	input, marked := openAIInput(turn.Messages)
	payload := map[string]any{"model": p.Model, "instructions": turn.SystemPrompt, "input": input, "tools": tools, "tool_choice": "auto", "max_output_tokens": turn.MaxTokens}
	if marked {
		// By default OpenAI also writes the end of the conversation to the cache, which costs
		// more than plain input and which no later decision reads.
		payload["prompt_cache_options"] = map[string]any{"mode": "explicit"}
	}
	if p.ReasoningEffort != "" {
		payload["reasoning"] = map[string]any{"effort": p.ReasoningEffort}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return agents.ModelTurnResult{}, err
	}
	endpoint := p.Endpoint
	if endpoint == "" {
		endpoint = "https://api.openai.com/v1/responses"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return agents.ModelTurnResult{}, err
	}
	request.Header.Set("Authorization", "Bearer "+p.APIKey)
	request.Header.Set("Content-Type", "application/json")
	var decoded struct {
		Model      string         `json:"model"`
		Output     []openAIOutput `json:"output"`
		Incomplete struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Usage *struct {
			Input        int64 `json:"input_tokens"`
			Output       int64 `json:"output_tokens"`
			InputDetails struct {
				Cached     *int64 `json:"cached_tokens"`
				CacheWrite *int64 `json:"cache_write_tokens"`
			} `json:"input_tokens_details"`
			OutputDetails struct {
				Reasoning *int64 `json:"reasoning_tokens"`
			} `json:"output_tokens_details"`
		} `json:"usage"`
	}
	if err := doJSON(p.Client, request, "OpenAI", &decoded); err != nil {
		return agents.ModelTurnResult{}, err
	}
	result, err := openAIResult(decoded.Output)
	result.Model = decoded.Model
	if err == nil && decoded.Incomplete.Reason == "max_output_tokens" {
		err = ErrOutputLimit
	}
	if usage := decoded.Usage; usage != nil {
		result.Usage = agents.Usage{
			TokensReported: true, Requests: 1, InputTokens: usage.Input, OutputTokens: usage.Output,
			CachedInputTokens: usage.InputDetails.Cached, CacheWriteInputTokens: usage.InputDetails.CacheWrite,
			ReasoningOutputTokens: usage.OutputDetails.Reasoning,
		}
	}
	return result, err
}

// openAIInput sends the conversation as Responses input items: messages keep their
// roles, earlier calls become function_call items, and results become
// function_call_output items matched by call_id. It also reports whether any message
// has a part marked for the prompt cache.
func openAIInput(messages []agents.Message) (items []map[string]any, marked bool) {
	items = make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		switch message.Role {
		case "tool":
			items = append(items, map[string]any{"type": "function_call_output", "call_id": message.ToolCallID, "output": message.Content})
		case "assistant":
			if strings.TrimSpace(message.Content) != "" {
				items = append(items, map[string]any{"role": "assistant", "content": message.Content})
			}
			for _, call := range message.ToolCalls {
				items = append(items, map[string]any{"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": string(toolArguments(call))})
			}
		default:
			stable, rest := splitAtCacheBoundaries(message)
			if len(stable) == 0 {
				items = append(items, map[string]any{"role": "user", "content": rest})
				continue
			}
			items = append(items, map[string]any{"role": "user", "content": openAIMarkedParts(stable, rest)})
			marked = true
		}
	}
	return items, marked
}

// openAIMarkedParts ends a cached part after each stable text, so later decisions read the
// tools, the instructions and those texts from the cache. OpenAI reuses whole marked parts
// only, so the rest, which changes with every decision, is a part of its own.
func openAIMarkedParts(stable []string, rest string) []map[string]any {
	parts := make([]map[string]any, 0, len(stable)+1)
	for _, text := range stable {
		parts = append(parts, map[string]any{"type": "input_text", "text": text, "prompt_cache_breakpoint": map[string]any{"mode": "explicit"}})
	}
	return append(parts, map[string]any{"type": "input_text", "text": rest})
}

func openAITools(definitions []agents.ToolDefinition) ([]map[string]any, error) {
	tools := make([]map[string]any, 0, len(definitions))
	for _, tool := range definitions {
		var schema any
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			return nil, err
		}
		// MCP tools may contain optional fields and JSON Schema keywords that do not
		// satisfy the Responses API's strict-schema subset. Keep the source schema
		// intact and let the MCP server perform authoritative input validation.
		tools = append(tools, map[string]any{"type": "function", "name": tool.Name, "description": tool.Description, "parameters": schema})
	}
	return tools, nil
}

func openAIResult(output []openAIOutput) (agents.ModelTurnResult, error) {
	result := agents.ModelTurnResult{Usage: agents.Usage{Requests: 1}}
	for _, item := range output {
		for _, content := range item.Content {
			if content.Type == "refusal" {
				return result, ErrRefusal
			}
		}
		if item.Type == "function_call" {
			result.ToolCalls = append(result.ToolCalls, agents.ToolCall{ID: item.CallID, Name: item.Name, Arguments: json.RawMessage(item.Arguments)})
		}
	}
	return result, nil
}
