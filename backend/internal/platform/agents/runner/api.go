// Runs a bounded provider/tool loop over MCP, tracking usage and stopping on acceptance,
// failure, or lack of progress.

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"go.opentelemetry.io/otel/attribute"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
)

type APIRunner struct {
	Provider  agents.TurnProvider
	Connector MCPConnector
	// PrefetchContext fetches the context of a task that allows it before the first turn
	// and sends it in the prompt, so the model can answer in one request.
	PrefetchContext bool
}

func (r APIRunner) Run(ctx context.Context, session agents.Session) (agents.Result, error) {
	delivery := prefetchDelivery(r.PrefetchContext, session)
	result, err := r.run(ctx, session, delivery)
	if result.ProviderData == nil {
		result.ProviderData = map[string]any{}
	}
	result.ProviderData["contextDelivery"] = delivery
	return result, err
}

func (r APIRunner) run(ctx context.Context, session agents.Session, delivery string) (agents.Result, error) {
	connector := r.Connector
	if connector == nil {
		connector = MCPClient{}
	}
	clientSession, err := connector.Connect(ctx, session)
	if err != nil {
		return agents.Result{ErrorCategory: "mcp_connect"}, err
	}
	defer clientSession.Close()
	tools, err := clientSession.Tools(ctx)
	if err != nil {
		return agents.Result{ErrorCategory: "mcp_discovery"}, err
	}
	first, err := firstMessage(ctx, clientSession, session, delivery)
	if err != nil {
		return agents.Result{ErrorCategory: "mcp_context"}, err
	}
	clientSession = trimmedContextSession{ToolSession: clientSession, task: session.Task}
	messages := []agents.Message{first}
	usage := agents.Usage{Scope: "api_calls", ModelCalls: new(int64)}
	resolvedModel := ""
	// Every outcome after the first turn carries the summed usage and the model the
	// provider last reported.
	finish := func(result agents.Result, err error) (agents.Result, error) {
		result.Usage = usage
		result.RecordResolvedModel(resolvedModel)
		return result, err
	}
	for step := 0; step < session.Profile.MaxSteps; step++ {
		turnCtx, span := generationSpan(ctx, session, "api_call")
		messageJSON, _ := json.Marshal(messages)
		toolJSON, _ := json.Marshal(tools)
		span.SetAttributes(
			attribute.String("battlefield.context_delivery", delivery),
			attribute.Int("battlefield.prompt.system_bytes", len(session.Task.SystemPrompt)),
			attribute.Int("battlefield.prompt.message_json_bytes", len(messageJSON)),
			attribute.Int("battlefield.prompt.tool_schema_json_bytes", len(toolJSON)),
		)
		turn, err := r.Provider.NextTurn(turnCtx, agents.ModelTurnRequest{SystemPrompt: session.Task.SystemPrompt, Messages: messages, Tools: tools, MaxTokens: session.Profile.MaxOutputTokens})
		finishGeneration(span, turn.Usage, err != nil)
		addTurnUsage(&usage, turn.Usage)
		if turn.Model != "" {
			resolvedModel = turn.Model
		}
		if err != nil {
			return finish(agents.Result{ErrorCategory: providerErrorCategory(ctx, err)}, err)
		}
		if len(turn.ToolCalls) == 0 {
			return finish(agents.Result{ErrorCategory: "no_progress"}, fmt.Errorf("provider returned no tool call"))
		}
		calls := withCallIDs(turn.ToolCalls, step)
		messages = append(messages, agents.Message{Role: "assistant", Content: turn.Text, ToolCalls: calls, ProviderContent: turn.ProviderContent})
		accepted, updatedMessages, err := executeToolCalls(ctx, clientSession, calls, messages, session.Task.Tools)
		if err != nil {
			return finish(agents.Result{ErrorCategory: toolErrorCategory(err)}, err)
		}
		messages = updatedMessages
		if accepted {
			return finish(agents.Result{Accepted: true}, nil)
		}
	}
	return finish(agents.Result{ErrorCategory: "step_limit"}, fmt.Errorf("provider exceeded %d steps", session.Profile.MaxSteps))
}

// addTurnUsage adds one model call and its reported usage to the session's total.
func addTurnUsage(total *agents.Usage, turn agents.Usage) {
	*total.ModelCalls++
	total.TokensReported = total.TokensReported || turn.TokensReported
	sumOptional(&total.CachedInputTokens, turn.CachedInputTokens)
	sumOptional(&total.CacheWriteInputTokens, turn.CacheWriteInputTokens)
	sumOptional(&total.ReasoningOutputTokens, turn.ReasoningOutputTokens)
	total.InputTokens += turn.InputTokens
	total.OutputTokens += turn.OutputTokens
	total.Requests += max(1, turn.Requests)
}

// firstMessage renders the task's first message, with the context inline when it is
// prefetched. The fetch goes through the raw session: fetchSessionContext applies the
// trimming that trimmedContextSession adds to model tool calls.
func firstMessage(ctx context.Context, client ToolSession, session agents.Session, delivery string) (agents.Message, error) {
	var inline json.RawMessage
	if delivery == "prefetch" {
		var err error
		if inline, err = fetchSessionContext(ctx, client, session); err != nil {
			return agents.Message{}, err
		}
	}
	return session.Task.FirstMessage(inline), nil
}

func providerErrorCategory(ctx context.Context, err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, providers.ErrRefusal) {
		return "refusal"
	}
	if errors.Is(err, providers.ErrRateLimit) {
		return "rate_limit"
	}
	if errors.Is(err, providers.ErrOutputLimit) {
		return "output_limit"
	}
	return "provider"
}

var errUnauthorizedTool = errors.New("unauthorized tool")

// trimmedContextSession trims the context a model reads with a tool call as the task asks.
type trimmedContextSession struct {
	ToolSession
	task agents.Task
}

func (s trimmedContextSession) Call(ctx context.Context, call agents.ToolCall) (json.RawMessage, bool, error) {
	payload, accepted, err := s.ToolSession.Call(ctx, call)
	if err == nil && call.Name == s.task.ContextTool {
		payload = trimContext(s.task, payload)
	}
	return payload, accepted, err
}

// executeToolCalls runs calls only for tools in allowed; an empty list allows none.
func executeToolCalls(ctx context.Context, session ToolSession, calls []agents.ToolCall, messages []agents.Message, allowed []string) (bool, []agents.Message, error) {
	for _, call := range calls {
		if !slices.Contains(allowed, call.Name) {
			return false, messages, fmt.Errorf("%w: provider requested unsupported tool %q", errUnauthorizedTool, call.Name)
		}
		payload, accepted, err := session.Call(ctx, call)
		if err != nil {
			return false, messages, err
		}
		messages = append(messages, agents.Message{Role: "tool", ToolCallID: call.ID, Name: call.Name, Content: string(payload)})
		if accepted {
			return true, messages, nil
		}
	}
	return false, messages, nil
}

// Providers that do not identify calls get stable per-turn IDs, so every result in the
// conversation can be matched to the call it answers.
func withCallIDs(calls []agents.ToolCall, step int) []agents.ToolCall {
	identified := slices.Clone(calls)
	for i := range identified {
		if identified[i].ID == "" {
			identified[i].ID = fmt.Sprintf("call_%d_%d", step, i)
		}
	}
	return identified
}

func toolErrorCategory(err error) string {
	if errors.Is(err, errUnauthorizedTool) {
		return "unauthorized_tool"
	}
	return "mcp_tool"
}
