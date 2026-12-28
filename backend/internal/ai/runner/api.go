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

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/agentview"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/prompts"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
)

type APIRunner struct {
	Provider  agents.TurnProvider
	Connector MCPConnector
	// PrefetchContext fetches a battle decision's context before the first turn and
	// sends it in the prompt, so the model can submit a plan in one request.
	PrefetchContext bool
}

func (r APIRunner) Run(ctx context.Context, session ai.DecisionSession) (ai.DecisionResult, error) {
	delivery := prefetchDelivery(r.PrefetchContext, session)
	result, err := r.run(ctx, session, delivery)
	if result.ProviderData == nil {
		result.ProviderData = map[string]any{}
	}
	result.ProviderData["contextDelivery"] = delivery
	return result, err
}

func (r APIRunner) run(ctx context.Context, session ai.DecisionSession, delivery string) (ai.DecisionResult, error) {
	connector := r.Connector
	if connector == nil {
		connector = MCPClient{}
	}
	clientSession, err := connector.Connect(ctx, session.MCPURL, session.CapabilityToken)
	if err != nil {
		return ai.DecisionResult{ErrorCategory: "mcp_connect"}, err
	}
	defer clientSession.Close()
	tools, err := clientSession.Tools(ctx)
	if err != nil {
		return ai.DecisionResult{ErrorCategory: "mcp_discovery"}, err
	}
	first, err := firstMessage(ctx, clientSession, session, delivery)
	if err != nil {
		return ai.DecisionResult{ErrorCategory: "mcp_context"}, err
	}
	clientSession = identityContextSession{DecisionToolSession: clientSession, identity: session}
	messages := []agents.Message{first}
	usage := agents.Usage{Scope: "api_calls", ModelCalls: new(int64)}
	resolvedModel := ""
	// Every outcome after the first turn carries the summed usage and the model the
	// provider last reported.
	finish := func(result ai.DecisionResult, err error) (ai.DecisionResult, error) {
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
			attribute.Int("battlefield.prompt.system_bytes", len(prompts.SessionSystem(session))),
			attribute.Int("battlefield.prompt.message_json_bytes", len(messageJSON)),
			attribute.Int("battlefield.prompt.tool_schema_json_bytes", len(toolJSON)),
		)
		turn, err := r.Provider.NextTurn(turnCtx, agents.ModelTurnRequest{SystemPrompt: prompts.SessionSystem(session), Messages: messages, Tools: tools, MaxTokens: session.Profile.MaxOutputTokens})
		finishGeneration(span, turn.Usage, err != nil)
		addTurnUsage(&usage, turn.Usage)
		if turn.Model != "" {
			resolvedModel = turn.Model
		}
		if err != nil {
			return finish(ai.DecisionResult{ErrorCategory: providerErrorCategory(ctx, err)}, err)
		}
		if len(turn.ToolCalls) == 0 {
			return finish(ai.DecisionResult{ErrorCategory: "no_progress"}, fmt.Errorf("provider returned no tool call"))
		}
		calls := withCallIDs(turn.ToolCalls, step)
		messages = append(messages, agents.Message{Role: "assistant", Content: turn.Text, ToolCalls: calls, ProviderContent: turn.ProviderContent})
		accepted, updatedMessages, err := executeToolCalls(ctx, clientSession, calls, messages, prompts.SessionToolNames(session))
		if err != nil {
			return finish(ai.DecisionResult{ErrorCategory: toolErrorCategory(err)}, err)
		}
		messages = updatedMessages
		if accepted {
			return finish(ai.DecisionResult{Accepted: true}, nil)
		}
	}
	return finish(ai.DecisionResult{ErrorCategory: "step_limit"}, fmt.Errorf("provider exceeded %d steps", session.Profile.MaxSteps))
}

// addTurnUsage adds one model call and its reported usage to the decision's total.
func addTurnUsage(total *agents.Usage, turn agents.Usage) {
	*total.ModelCalls++
	total.TokensReported = total.TokensReported || turn.TokensReported
	sumOptional(&total.CachedInputTokens, turn.CachedInputTokens)
	sumOptional(&total.ReasoningOutputTokens, turn.ReasoningOutputTokens)
	total.InputTokens += turn.InputTokens
	total.OutputTokens += turn.OutputTokens
	total.Requests += max(1, turn.Requests)
}

// firstMessage renders the decision prompt, with the context inline when it is
// prefetched. The fetch goes through the raw session: fetchSessionContext applies the
// identity deduplication that identityContextSession adds to model tool calls.
func firstMessage(ctx context.Context, client DecisionToolSession, session ai.DecisionSession, delivery string) (agents.Message, error) {
	var inline json.RawMessage
	if delivery == "prefetch" {
		var err error
		if inline, err = fetchSessionContext(ctx, client, session); err != nil {
			return agents.Message{}, err
		}
	}
	return prompts.SessionDecisionMessage(session, inline), nil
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
	return "provider"
}

var errUnauthorizedTool = errors.New("unauthorized tool")

type identityContextSession struct {
	DecisionToolSession
	identity ai.DecisionSession
}

func (s identityContextSession) Call(ctx context.Context, call agents.ToolCall) (json.RawMessage, bool, error) {
	payload, accepted, err := s.DecisionToolSession.Call(ctx, call)
	if err == nil && call.Name == "get_decision_context" {
		payload = agentview.SessionContextPayload(s.identity, payload)
	}
	return payload, accepted, err
}

// executeToolCalls runs calls only for tools in allowed; an empty list allows none.
func executeToolCalls(ctx context.Context, session DecisionToolSession, calls []agents.ToolCall, messages []agents.Message, allowed []string) (bool, []agents.Message, error) {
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
