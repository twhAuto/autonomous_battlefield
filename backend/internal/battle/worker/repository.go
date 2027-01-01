// Defines the persistence contract the simulation worker needs; the job and lease
// types it uses live in battle/queue.

package worker

import (
	"context"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
)

// Repository describes the durable queue operations required by the worker.
type Repository interface {
	BattlePaused(context.Context, queue.Lease) (bool, error)
	// BattleStopped tells whether somebody stopped the battle during the attempt of a lease
	// that the worker has lost.
	BattleStopped(ctx context.Context, lease queue.Lease) (bool, error)
	ExpireBattles(context.Context) error
	FailExhaustedBattles(context.Context, int) error
	ClaimBattle(context.Context, string, time.Duration, int) (*queue.Job, error)
	SaveTick(context.Context, queue.Lease, game.Transition, time.Duration) error
	HeartbeatBattle(context.Context, queue.Lease, time.Duration) error
	CompleteBattle(context.Context, queue.Lease, game.Transition) error
	FailBattle(context.Context, queue.Lease, string, string) error
	RequeueBattle(context.Context, queue.Lease) error
}

// DecisionRepository is the decision persistence the engine needs.
type DecisionRepository interface {
	// CreateOrReuseDecision opens a decision. Its plan is there at once when the parameters
	// name one, or when an earlier attempt decided the same. It returns queue.ErrLeaseLost when
	// a model would be asked for an attempt that has ended.
	CreateOrReuseDecision(context.Context, ai.CreateDecisionParams) (ai.DecisionRecord, error)
	ListFactionMemory(ctx context.Context, battleID string, attempt int, factionID string, beforeTick uint64) ([]ai.FactionMemoryEntry, error)
	ListWindowDecisions(ctx context.Context, battleID string, attempt int, targetTick uint64) ([]ai.DecisionRecord, error)
	// CountPendingWindowDecisions counts the decisions a model can still answer. It is cheap
	// enough to poll while models work.
	CountPendingWindowDecisions(ctx context.Context, battleID string, attempt int, targetTick uint64) (int, error)
	// SettleDecision stores the plan that the battle plays: the model's, or the fallback when
	// there is none. The returned decision has no plan when its battle was stopped.
	SettleDecision(ctx context.Context, id string, fallback controller.PlanProposal, source string) (ai.DecisionRecord, error)
}
