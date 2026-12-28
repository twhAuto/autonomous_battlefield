// Builds comparison runners from YAML variants and applies the command's live-provider
// limits before evaluating the corpus.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	aieval "github.com/twhAuto/autonomous_battlefield/backend/internal/ai/eval"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/cliisolation"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/providers"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/runner"
)

type comparisonConfig struct {
	KnowledgeRetrieval ai.KnowledgeLimits        `yaml:"knowledgeRetrieval"`
	Variants           []comparisonVariantConfig `yaml:"variants"`
}
type comparisonVariantConfig struct {
	ReasoningEffort  string `yaml:"reasoningEffort"`
	PrefetchContext  bool   `yaml:"prefetchContext"`
	WithoutKnowledge bool   `yaml:"withoutKnowledge"`
	ID               string `yaml:"id"`
	Provider         string `yaml:"provider"`
	Model            string `yaml:"model"`
	WithoutMemory    bool   `yaml:"withoutMemory"`
}

func runComparison(configPath, casesPath, jsonPath, corpus string, prices aieval.PriceBook, options aieval.ComparisonOptions) error {
	file, err := os.Open(configPath)
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	config := comparisonConfig{KnowledgeRetrieval: ai.DefaultKnowledgeLimits()}
	if err := decoder.Decode(&config); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errors.New("comparison config must contain one YAML document")
	}
	if err := config.KnowledgeRetrieval.Validate(); err != nil {
		return err
	}
	options.KnowledgeRetrieval = config.KnowledgeRetrieval
	var variants []aieval.ComparisonVariant
	for _, v := range config.Variants {
		variant, err := makeComparisonVariant(v, prices)
		if err != nil {
			return err
		}
		variants = append(variants, variant)
	}
	cases, err := aieval.LoadCases(casesPath)
	if err != nil {
		return err
	}
	report, err := (aieval.Runner{CorpusVersion: corpus, Prices: prices}).Compare(context.Background(), cases, variants, options)
	if err != nil {
		return err
	}
	payload, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(jsonPath), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(jsonPath, append(payload, '\n'), 0600); err != nil {
		return err
	}
	if !report.Passed {
		return errors.New("comparison contains unsuccessful decisions; see JSON report")
	}
	return nil
}

func makeComparisonVariant(v comparisonVariantConfig, prices aieval.PriceBook) (aieval.ComparisonVariant, error) {
	result := aieval.ComparisonVariant{
		ID:               v.ID,
		Provider:         v.Provider,
		Model:            v.Model,
		ReasoningEffort:  v.ReasoningEffort,
		PrefetchContext:  v.PrefetchContext,
		WithoutMemory:    v.WithoutMemory,
		WithoutKnowledge: v.WithoutKnowledge,
		Runtime:          "api",
	}
	if err := validateComparisonOptions(v); err != nil {
		return result, err
	}
	if v.Provider == "scripted" {
		result.Model = "scripted"
		result.NewRunner = func() agents.Runner { return runner.APIRunner{Provider: &comparisonBaseline{}} }
		return result, nil
	}
	if os.Getenv("AI_EVAL_ALLOW_LIVE") != "1" {
		return result, errors.New("live comparison requires AI_EVAL_ALLOW_LIVE=1")
	}
	if v.Model == "" {
		return result, errors.New("live comparison requires an explicit model")
	}
	switch v.Provider {
	case "openai", "gemini":
		return makeAPIComparisonVariant(v, prices, result)
	case cliisolation.ProviderCodex, cliisolation.ProviderAntigravity, cliisolation.ProviderClaude:
		result.Runtime = "cli"
		result.NewRunner = func() agents.Runner {
			return runner.CLIRunner{Provider: v.Provider, Model: v.Model, ReasoningEffort: v.ReasoningEffort, PrefetchContext: v.PrefetchContext}
		}
	default:
		return result, fmt.Errorf("unsupported comparison provider %q", v.Provider)
	}
	return result, nil
}

func makeAPIComparisonVariant(v comparisonVariantConfig, prices aieval.PriceBook, result aieval.ComparisonVariant) (aieval.ComparisonVariant, error) {
	if os.Getenv("AI_EVAL_ALLOW_PAID") != "1" {
		return result, errors.New("API comparison requires AI_EVAL_ALLOW_PAID=1")
	}
	if _, ok := prices.Estimate(v.Model, agents.Usage{}); !ok {
		return result, fmt.Errorf("model %q has no reviewed pricing entry", v.Model)
	}
	keyName := "OPENAI_API_KEY"
	if v.Provider == "gemini" {
		keyName = "GEMINI_API_KEY"
	}
	key := os.Getenv(keyName)
	if key == "" {
		return result, fmt.Errorf("%s is required", keyName)
	}
	result.NewRunner = func() agents.Runner {
		var provider agents.TurnProvider = &providers.OpenAI{APIKey: key, Model: v.Model}
		if v.Provider == "gemini" {
			provider = &providers.Gemini{APIKey: key, Model: v.Model}
		}
		return runner.APIRunner{Provider: provider, PrefetchContext: v.PrefetchContext}
	}
	return result, nil
}

// validateComparisonOptions accepts prefetchContext on live API and CLI variants,
// and reasoningEffort only on CLI variants.
func validateComparisonOptions(v comparisonVariantConfig) error {
	cli := v.Provider == cliisolation.ProviderCodex || v.Provider == cliisolation.ProviderClaude || v.Provider == cliisolation.ProviderAntigravity
	if v.PrefetchContext && !cli && v.Provider != "openai" && v.Provider != "gemini" {
		return errors.New("prefetchContext requires a live API or CLI comparison provider")
	}
	if v.ReasoningEffort == "" {
		return nil
	}
	if !cli {
		return errors.New("reasoningEffort requires a CLI comparison provider")
	}
	option := agents.ModelOption{ID: v.Model, ReasoningEfforts: []string{v.ReasoningEffort}}
	return agents.ValidateModelOptions(agents.ModelProfile{ID: v.ID, Runtime: "cli", Provider: v.Provider, ModelOptions: []agents.ModelOption{option}})
}

// The free baseline exercises the real API/MCP path using only legal context.
// It is a plumbing check, not evidence of model or memory quality.
type comparisonBaseline struct{ step int }

func (p *comparisonBaseline) NextTurn(_ context.Context, request agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	p.step++
	if p.step == 1 {
		var id string
		for _, message := range request.Messages {
			_, tail, found := strings.Cut(message.Content, "Resolve battlefield decision ")
			if found {
				id = strings.TrimSuffix(strings.Fields(tail)[0], ".")
			}
		}
		args, _ := json.Marshal(map[string]string{"requestId": id})
		return agents.ModelTurnResult{ToolCalls: []agents.ToolCall{{Name: "get_decision_context", Arguments: args}}}, nil
	}
	var envelope struct {
		Context struct {
			RequestID       string `json:"requestId"`
			ExpectedVersion int64  `json:"expectedVersion"`
			TargetTick      uint64 `json:"targetTick"`
			Legal           struct {
				ActionKinds []string `json:"actionKinds"`
			} `json:"legal"`
		} `json:"context"`
	}
	if json.Unmarshal([]byte(request.Messages[len(request.Messages)-1].Content), &envelope) != nil || len(envelope.Context.Legal.ActionKinds) == 0 {
		return agents.ModelTurnResult{}, errors.New("baseline requires legal context")
	}
	c := envelope.Context
	args, _ := json.Marshal(
		map[string]any{
			"requestId":              c.RequestID,
			"idempotencyKey":         "baseline",
			"expectedVersion":        c.ExpectedVersion,
			"targetTick":             c.TargetTick,
			"name":                   "baseline",
			"rationale":              "Use a legal action from the visible context.",
			"actionWeights":          map[string]int64{c.Legal.ActionKinds[0]: 1000},
			"reserveGold":            0,
			"spendOrder":             []string{},
			"constructionPriorities": []any{},
			"recruitmentPriorities":  []string{},
			"recruitmentOrders":      []any{},
		},
	)
	return agents.ModelTurnResult{ToolCalls: []agents.ToolCall{{Name: "submit_strategy_plan", Arguments: args}}, Usage: agents.Usage{Requests: 1}}, nil
}
