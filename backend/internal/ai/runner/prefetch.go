// Fetches a session's scoped context before the model runs, so the prompt carries it
// inline, and rejects context that does not belong to the session's request.

package runner

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/agentview"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/prompts"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

// prefetchDelivery reports how a battle session receives its context: inline when
// prefetch is enabled, otherwise through the model's own tool call. Background
// generation always fetches its context with a tool call.
func prefetchDelivery(prefetch bool, session ai.DecisionSession) string {
	if prefetch && session.JobType != "faction_background" {
		return "prefetch"
	}
	return "tool"
}

func fetchSessionContext(ctx context.Context, client DecisionToolSession, session ai.DecisionSession) (json.RawMessage, error) {
	arguments, _ := json.Marshal(map[string]string{"requestId": session.RequestID})
	payload, _, err := client.Call(ctx, agents.ToolCall{Name: prompts.SessionToolNames(session)[0], Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if len(payload) > 64<<10 {
		return nil, fmt.Errorf("decision context exceeds 64 KiB prompt limit")
	}
	var result struct {
		// Validate metadata without decoding compact tables as canonical structs.
		Context struct {
			RequestID       string `json:"requestId"`
			TargetTick      uint64 `json:"targetTick"`
			Opening         bool   `json:"opening"`
			ExpectedVersion int64  `json:"expectedVersion"`
		} `json:"context"`
	}
	if json.Unmarshal(payload, &result) != nil || result.Context.RequestID != session.RequestID ||
		(session.JobType != "faction_background" && ((result.Context.TargetTick == 0 && !result.Context.Opening) || result.Context.ExpectedVersion < 1)) {
		return nil, fmt.Errorf("invalid decision context metadata")
	}
	return agentview.SessionContextPayload(session, payload), nil
}
