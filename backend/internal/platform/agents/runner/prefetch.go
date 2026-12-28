// Fetches a session's scoped context before the model runs, so the prompt carries it
// inline, and rejects context that does not belong to the session's request.

package runner

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

// prefetchDelivery reports how a session receives its context: inline when prefetch is
// enabled and the task allows it, otherwise through the model's own tool call.
func prefetchDelivery(prefetch bool, session agents.Session) string {
	if prefetch && session.Task.InlineContext {
		return "prefetch"
	}
	return "tool"
}

func fetchSessionContext(ctx context.Context, client ToolSession, session agents.Session) (json.RawMessage, error) {
	arguments, _ := json.Marshal(map[string]string{"requestId": session.RequestID})
	payload, _, err := client.Call(ctx, agents.ToolCall{Name: session.Task.ContextTool, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	if len(payload) > 64<<10 {
		return nil, fmt.Errorf("session context exceeds 64 KiB prompt limit")
	}
	var result struct {
		Context struct {
			RequestID string `json:"requestId"`
		} `json:"context"`
	}
	if json.Unmarshal(payload, &result) != nil || result.Context.RequestID != session.RequestID {
		return nil, fmt.Errorf("session context belongs to another request")
	}
	if session.Task.CheckContext != nil {
		if err := session.Task.CheckContext(payload); err != nil {
			return nil, err
		}
	}
	return trimContext(session.Task, payload), nil
}

func trimContext(task agents.Task, payload json.RawMessage) json.RawMessage {
	if task.TrimContext == nil {
		return payload
	}
	return task.TrimContext(payload)
}
