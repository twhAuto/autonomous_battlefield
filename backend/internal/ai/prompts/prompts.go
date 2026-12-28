// Embeds shared model instructions and derives prompt versions; renders the prompts of each
// kind of job.

package prompts

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/agentview"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/faction"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

// All instructions are embedded and versioned together. The digest changes even
// if an editor forgets to bump the human-readable version.
//
//go:embed battlefield-agent.txt
var systemPromptTemplate string

//go:embed decision.txt
var decisionPromptTemplate string

//go:embed tool-context.txt
var toolContextTemplate string

//go:embed inline-context.txt
var inlineContextTemplate string

//go:embed inline-blocks.txt
var inlineBlocksTemplate string

//go:embed identity.txt
var identityPromptTemplate string

//go:embed background-generation.txt
var backgroundGenerationPrompt string

//go:embed background-decision.txt
var backgroundDecisionTemplate string

var GenerationSystem = fmt.Sprintf(strings.TrimSpace(backgroundGenerationPrompt), faction.MaxBackgroundLength)
var GenerationVersion = generationPromptVersion(GenerationSystem, backgroundDecisionTemplate)

var System = strings.TrimSpace(systemPromptTemplate)
var DecisionInstructions = strings.TrimSpace(decisionPromptTemplate)

var identityTemplate = strings.TrimSpace(identityPromptTemplate)

// Version fingerprints battle prompts as assembled for a fixed sample request, so a
// change to template wording, assembly order or wiring always yields a new version.
var Version = fmt.Sprintf("battlefield-agent-v11.%x", sha256.Sum256([]byte(versionSample())))

const versionContextSample = `{"context":{"schemaVersion":"v4","encoding":"tables-v1","continuousProduction":true,"knowledge":{"mechanics":"sample"},"legal":{"actionKinds":[],` +
	`"units":[],"buildings":[],"upgrades":[],"recruitmentSources":[],"economySites":[],"constructionRuns":[],"goldMineSites":[]},"view":{"map":{},` +
	`"unitProfiles":[],"buildingProfiles":[],"unitMap":{},"state":{}},"factionName":"name","background":"background","doctrine":"doctrine",` +
	`"battleId":"battle","factionId":"faction","ownedUpgradeIds":[],"economy":{},"activePlan":{},"memory":[],"memoryEconomyShared":{},"referenceUnits":[],` +
	`"futureField":null,"requestId":"version-sample","targetTick":1,"expectedVersion":2,"observationVersion":3,"observationHash":"hash","opening":false}}`

func versionSample() string {
	request := ai.DecisionRequest{RequestID: "version-sample", FactionName: "name", Background: "background", Doctrine: "doctrine"}
	// Exercise both delivery layouts and all ordered leaves. Policy selection data
	// is included too, so changing a rule removal cannot reuse old provenance.
	inline := []byte(versionContextSample)
	return strings.Join([]string{
		System, Decision(request, nil), Decision(request, []byte("{}")), Decision(request, inline), continuousDecisionPolicy(), ruleDuplicatesJSON,
	}, "\x00")
}

func generationPromptVersion(system, decision string) string {
	return fmt.Sprintf("faction-background-v2.%x", sha256.Sum256([]byte(system+"\x00"+decision)))
}

// contextDelivery is the request-specific suffix: request ID and any inline
// battlefield context. Everything before it must stay stable across decisions
// so provider prompt caches can reuse the prefix.
func contextDelivery(requestID string, inlineContext []byte) string {
	if inlineContext == nil {
		return fmt.Sprintf(strings.TrimSpace(toolContextTemplate), requestID)
	}
	return strings.TrimSpace(inlineContextTemplate) + "\nBEGIN_BATTLEFIELD_CONTEXT\n" + string(inlineContext) + "\nEND_BATTLEFIELD_CONTEXT"
}

// Generation is the first user message of a background-generation job.
func Generation(requestID string, inline []byte) string {
	prompt := fmt.Sprintf(strings.TrimSpace(backgroundDecisionTemplate), requestID)
	if inline != nil {
		prompt += "\nBEGIN_BACKGROUND_CONTEXT\n" + string(inline) + "\nEND_BACKGROUND_CONTEXT"
	}
	return prompt
}

// Decision is the first user message of a battle decision.
func Decision(request ai.DecisionRequest, inline []byte) string {
	return strings.Join(decisionSegments(request, inline), "")
}

// DecisionMessage is Decision with a cache boundary after each segment that later
// decisions repeat.
func DecisionMessage(request ai.DecisionRequest, inline []byte) agents.Message {
	segments := decisionSegments(request, inline)
	message := agents.Message{Role: "user", Content: strings.Join(segments, "")}
	offset := 0
	for _, segment := range segments[:len(segments)-1] {
		offset += len(segment)
		message.CacheBoundaries = append(message.CacheBoundaries, offset)
	}
	return message
}

// decisionSegments orders a battle prompt from most to least stable: the policy every
// battle shares, then the reference data a battle's decisions share when the context
// splits into blocks, then the faction identity and per-request data.
func decisionSegments(request ai.DecisionRequest, inline []byte) []string {
	identity, _ := json.Marshal(map[string]string{"name": request.FactionName, "background": request.Background, "doctrine": request.Doctrine})
	if reference, state, ok := agentview.ContextBlocks(inline); ok {
		return []string{
			contextPolicy(inline) + "\n" + strings.TrimSpace(inlineBlocksTemplate) + "\n",
			"BEGIN_BATTLEFIELD_REFERENCE\n" + string(reference) + "\nEND_BATTLEFIELD_REFERENCE\n",
			fmt.Sprintf(identityTemplate, string(identity)) + "\nBEGIN_BATTLEFIELD_CONTEXT\n" + string(state) + "\nEND_BATTLEFIELD_CONTEXT",
		}
	}
	return []string{DecisionInstructions + "\n", fmt.Sprintf(identityTemplate, string(identity)) + "\n" + contextDelivery(request.RequestID, inline)}
}
