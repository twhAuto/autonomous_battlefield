// Package ai defines provider-neutral decision contracts. It intentionally
// depends on bounded game views, never on authoritative persistence types.
package ai

import (
	"context"
	"fmt"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

const (
	ControllerScripted = "scripted"
	ControllerModel    = "model"
	ContextSchema      = "battlefield.decision-context.v4"
	PlanSchema         = "battlefield.strategy-plan.v3"
	ToolSchema         = "battlefield.mcp-tools.v9"
	// InvalidSubmissionLimit is the number of invalid model submissions that closes a
	// decision, so a model gets that many submissions: one plan and its repairs.
	InvalidSubmissionLimit = 3
)

type DecisionSession struct {
	FactionName     string
	Background      string
	JobType         string
	Doctrine        string
	RequestID       string
	CapabilityToken string
	MCPURL          string
	Profile         agents.ModelProfile
}

type DecisionResult struct {
	// Accepted means different things per runtime. API runners set it from the
	// gateway's submission result, so it means the plan was accepted. CLI runners set
	// it when the CLI ends successfully, which proves nothing about submission; the
	// agent executor then reports usage, and the gateway rejects that report unless
	// the decision is accepted, turning the result into plan_not_submitted.
	Accepted      bool
	ErrorCategory string
	Usage         agents.Usage
	ProviderData  map[string]any
}

// DecisionRunner is implemented by the shared API agent loop and CLI-owned
// loops. The engine only schedules durable records; it never calls a model.
type DecisionRunner interface {
	Run(context.Context, DecisionSession) (DecisionResult, error)
}

type DecisionContext struct {
	ContinuousProduction bool                    `json:"continuousProduction,omitempty"`
	UnitReference        *UnitReferenceSnapshot  `json:"unitReference,omitempty"`
	FactionName          string                  `json:"factionName,omitempty"`
	Background           string                  `json:"background,omitempty"`
	Doctrine             string                  `json:"doctrine,omitempty"`
	Opening              bool                    `json:"opening,omitempty"`
	OwnedUpgradeIDs      []string                `json:"ownedUpgradeIds,omitempty"`
	Knowledge            *DecisionKnowledge      `json:"knowledge,omitempty"`
	SchemaVersion        string                  `json:"schemaVersion"`
	RequestID            string                  `json:"requestId"`
	BattleID             string                  `json:"battleId"`
	FactionID            string                  `json:"factionId"`
	TargetTick           uint64                  `json:"targetTick"`
	ExpectedVersion      int64                   `json:"expectedVersion"`
	ObservationVersion   uint64                  `json:"observationVersion"`
	ObservationHash      string                  `json:"observationHash"`
	View                 game.View               `json:"view"`
	Economy              EconomyContext          `json:"economy"`
	Legal                LegalChoices            `json:"legal"`
	Memory               []FactionMemoryEntry    `json:"memory,omitempty"`
	ActivePlan           controller.PlanProposal `json:"activePlan"`
}

// Absent current counts are zero; an absent maximum is unlimited.
type EconomyContext struct {
	MaximumBuildings        int   `json:"maximumBuildings,omitempty"`
	CurrentBuildings        int   `json:"currentBuildings,omitempty"`
	MaximumUnits            int   `json:"maximumUnits,omitempty"`
	CurrentUnits            int   `json:"currentUnits,omitempty"`
	Gold                    int64 `json:"gold"`
	ProjectedIncome         int64 `json:"projectedIncome"`
	EconomyBuildingCost     int64 `json:"economyBuildingCost"`
	EconomyBuildingIncome   int64 `json:"economyBuildingIncome"`
	CurrentEconomyBuildings int   `json:"currentEconomyBuildings"`
	MaximumEconomyBuildings int   `json:"maximumEconomyBuildings,omitempty"`
}

type LegalChoices struct {
	Buildings          []game.BuildingType     `json:"buildings,omitempty"`
	RecruitmentSources []string                `json:"recruitmentSources,omitempty"`
	Upgrades           []game.Upgrade          `json:"upgrades,omitempty"`
	ActionKinds        []string                `json:"actionKinds"`
	Units              []game.UnitType         `json:"units"`
	EconomySites       []controller.Coordinate `json:"economySites"`
	// GoldMineSites are the only legal economy sites when view.state.goldMines is present.
	GoldMineSites []controller.Coordinate `json:"goldMineSites,omitempty"`
}

type PlanSubmission struct {
	RequestID       string                  `json:"requestId"`
	IdempotencyKey  string                  `json:"idempotencyKey"`
	ExpectedVersion int64                   `json:"expectedVersion"`
	TargetTick      uint64                  `json:"targetTick"`
	Plan            controller.PlanProposal `json:"plan"`
}

type ValidationIssue struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type SubmissionResult struct {
	Accepted bool              `json:"accepted"`
	Status   string            `json:"status"`
	Errors   []ValidationIssue `json:"errors,omitempty"`
}

type DecisionRecord struct {
	ClaimedAt           *time.Time
	ContextServedAt     *time.Time
	RunnerCompletedAt   *time.Time
	ReasoningEffort     string `json:"reasoningEffort,omitempty" yaml:"reasoningEffort,omitempty"`
	LeaseExpiresAt      *time.Time
	ID                  string
	BattleID            string
	Attempt             int
	FactionID           string
	TargetTick          uint64
	Version             int64
	Status              string
	ControllerType      string
	ProfileID           string
	Provider            string
	Runtime             string
	ModelIdentifier     string
	PromptVersion       string
	ToolSchemaVersion   string
	Observation         DecisionContext
	ObservationHash     string
	ResolvedPlan        *controller.PlanProposal
	FallbackSource      string
	ErrorCategory       string
	Usage               agents.Usage
	ProviderMetadata    map[string]any
	IdempotencyKey      string
	CapabilityHash      string
	CapabilityExpiresAt time.Time
	Traceparent         string
	Tracestate          string
	CreatedAt           time.Time
	ResolvedAt          *time.Time
}

type ReferenceIdentity struct {
	RulesetID      string `json:"rulesetId"`
	RulesetVersion string `json:"rulesetVersion"`
	Digest         string `json:"digest"`
}

type UnitReferenceSnapshot struct {
	ReferenceIdentity
	Units []UnitDetail `json:"units"`
}

type UnitDetail struct {
	UnitID string         `json:"unitId"`
	Stats  game.UnitType  `json:"stats"`
	Card   *game.UnitCard `json:"card,omitempty"`
}

type KnowledgeLimits struct {
	MaxUnitCards int `json:"maxUnitCards" yaml:"maxUnitCards"`
	MaxBytes     int `json:"maxBytes" yaml:"maxBytes"`
}

func DefaultKnowledgeLimits() KnowledgeLimits { return KnowledgeLimits{16, 16 << 10} }

func (l KnowledgeLimits) Validate() error {
	if l.MaxUnitCards <= 0 || l.MaxBytes <= 0 {
		return fmt.Errorf("knowledgeRetrieval limits must be positive")
	}
	return nil
}

type RetrievedCard struct {
	game.UnitCard
	Stats game.UnitType `json:"stats"`
}

type DecisionKnowledge struct {
	RulesetID      string          `json:"rulesetId"`
	RulesetVersion string          `json:"rulesetVersion"`
	Digest         string          `json:"digest"`
	Limits         KnowledgeLimits `json:"limits"`
	Mechanics      string          `json:"mechanics,omitempty"`
	Cards          []RetrievedCard `json:"cards"`
	SelectedIDs    []string        `json:"selectedIds"`
	SerializedSize int             `json:"serializedSize"`
	Truncated      bool            `json:"truncated"`
}

// FactionMemoryEntry contains only historical facts from a faction's authorized
// observation and its resolved plan. It never carries nested memory or raw text
// from providers. Status distinguishes accepted plans from engine fallbacks.
type FactionMemoryEntry struct {
	ObservationTick   uint64                  `json:"observationTick"`
	TargetTick        uint64                  `json:"targetTick"`
	Status            string                  `json:"status"`
	Economy           EconomyContext          `json:"economy"`
	OwnUnits          int                     `json:"ownUnits"`
	VisibleEnemyUnits int                     `json:"visibleEnemyUnits"`
	Plan              controller.PlanProposal `json:"plan"`
	Outcome           *PlanOutcome            `json:"outcome,omitempty"`
}

// PlanOutcome summarizes recorded results while a remembered plan was active,
// from its target tick until the next remembered plan or the current decision.
type PlanOutcome struct {
	ThroughTick             uint64          `json:"throughTick"`
	UnitsTrained            int             `json:"unitsTrained,omitempty"`
	UnitsLost               int             `json:"unitsLost,omitempty"`
	EnemyUnitsDestroyed     int             `json:"enemyUnitsDestroyed,omitempty"`
	BuildingsConstructed    int             `json:"buildingsConstructed,omitempty"`
	BuildingsLost           int             `json:"buildingsLost,omitempty"`
	EnemyBuildingsDestroyed int             `json:"enemyBuildingsDestroyed,omitempty"`
	Skipped                 []SkippedOrders `json:"skipped,omitempty"`
}

// SkippedOrders counts engine-skipped orders of one kind and reason.
type SkippedOrders struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}
