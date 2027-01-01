// Builds the adapter of a model provider from the name that model profiles use.

package providers

import (
	"fmt"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

// New returns the API adapter of a provider. An empty effort keeps the model's default.
func New(provider, apiKey, model, effort string) (agents.TurnProvider, error) {
	switch provider {
	case "openai":
		return &OpenAI{APIKey: apiKey, Model: model, ReasoningEffort: effort}, nil
	case "gemini":
		return &Gemini{APIKey: apiKey, Model: model, ReasoningEffort: effort}, nil
	case "anthropic":
		return &Anthropic{APIKey: apiKey, Model: model, ReasoningEffort: effort}, nil
	}
	return nil, fmt.Errorf("unsupported provider %q", provider)
}
