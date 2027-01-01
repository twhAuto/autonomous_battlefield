package eval

import (
	"encoding/json"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/agentview"
)

func countUnitDetailCalls(calls []string) int {
	n := 0
	for _, call := range calls {
		if call == "get_unit_details" {
			n++
		}
	}
	return n
}

// contextBytes is the size of the context that the gateway serves for an observation.
func contextBytes(observation ai.DecisionContext) int {
	payload, _ := json.Marshal(map[string]any{"context": agentview.Observation(observation)})
	return len(payload)
}
