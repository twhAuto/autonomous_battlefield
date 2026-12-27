package agentview

import (
	"encoding/json"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
)

// WithoutIdentity omits exact copies of what the prompt's faction identity already says. Never
// summarize user-authored identity or change the canonical inspector response.
func WithoutIdentity(request ai.DecisionRequest, payload json.RawMessage) json.RawMessage {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(payload, &envelope) != nil {
		return payload
	}
	var observation map[string]json.RawMessage
	if json.Unmarshal(envelope["context"], &observation) != nil || observation == nil {
		return payload
	}
	changed := false
	for key, value := range map[string]string{"factionName": request.FactionName, "background": request.Background, "doctrine": request.Doctrine} {
		if value != "" && sameContextJSON(observation[key], contextJSON(value)) {
			delete(observation, key)
			changed = true
		}
	}
	if !changed {
		return payload
	}
	envelope["context"] = orderedContext(observation)
	return contextJSON(envelope)
}
