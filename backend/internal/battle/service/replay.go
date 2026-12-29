// Rebuilds a finished battle's replay segments by resuming the engine from the stored
// decision-window checkpoint and re-simulating the ticks before the next window.

package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
	"go.opentelemetry.io/otel/attribute"
)

// ErrReplayUnavailable reports a battle that is still active, or whose final attempt
// saved no checkpoint for the requested segment, such as one finished before replays.
var ErrReplayUnavailable = errors.New("battle replay unavailable")

type ReplayService interface {
	GetBattleReplay(context.Context, string, uint64) (BattleReplay, error)
	GetSpectatorFrames(context.Context, string, int, uint64) (SpectatorFrames, error)
}

// StoredReplayFrame is a decision-window checkpoint saved with its own tick's events.
type StoredReplayFrame struct {
	Tick       uint64
	Checkpoint game.Checkpoint
	Events     []game.Event
}

type ReplayFrame struct {
	Tick   uint64       `json:"tick"`
	State  game.State   `json:"state"`
	Events []game.Event `json:"events"`
}

// BattleReplay is one segment: a checkpoint tick and the ticks before the next window.
// NextTick starts the following segment and is nil at the battle's final tick.
type BattleReplay struct {
	BattleID  string        `json:"battleId"`
	Attempt   int           `json:"attempt"`
	FinalTick uint64        `json:"finalTick"`
	FromTick  uint64        `json:"fromTick"`
	ToTick    uint64        `json:"toTick"`
	NextTick  *uint64       `json:"nextTick"`
	Frames    []ReplayFrame `json:"frames"`
}

var replayableStatuses = map[string]bool{"completed": true, "stopped": true, "failed": true}

// GetBattleReplay returns the segment containing tick from the battle's final attempt.
// Plans apply only at windows, so re-simulating within a segment needs none.
func (s *battleService) GetBattleReplay(ctx context.Context, id string, tick uint64) (replay BattleReplay, err error) {
	run, err := s.GetBattle(ctx, id)
	if err != nil {
		return BattleReplay{}, err
	}
	if !replayableStatuses[run.Status] {
		return BattleReplay{}, fmt.Errorf("%w: battle %q is %s", ErrReplayUnavailable, run.ID, run.Status)
	}
	if tick > run.CurrentTick {
		return BattleReplay{}, ErrInvalidBattle
	}
	ctx, span := tracing.StartSpan(ctx, "battlefield.api.battle_replay",
		attribute.String("battlefield.battle_id", run.ID),
		attribute.Int("battlefield.attempt", run.Attempt),
		attribute.Int64("battlefield.tick", int64(tick)),
	)
	defer func() { tracing.EndSpan(span, err) }()
	return s.replaySegment(ctx, run, tick, run.CurrentTick)
}

// SpectatorFrames carries only public state, without events, plans or checkpoints.
type SpectatorFrames struct {
	BattleID string       `json:"battleId"`
	Attempt  int          `json:"attempt"`
	States   []game.State `json:"states"`
}

const spectatorBatchSize = 8

// GetSpectatorFrames fills gaps in a viewer's timeline. The same attempt can
// be drained after settlement. Never simulate beyond its committed high-water mark.
func (s *battleService) GetSpectatorFrames(ctx context.Context, id string, attempt int, from uint64) (frames SpectatorFrames, err error) {
	run, err := s.GetBattle(ctx, id)
	if err != nil {
		return SpectatorFrames{}, err
	}
	if attempt < 1 {
		return SpectatorFrames{}, ErrInvalidBattle
	}
	if run.Attempt != attempt || (run.Status != "running" && !replayableStatuses[run.Status]) {
		return SpectatorFrames{}, ErrReplayUnavailable
	}
	if from > run.CurrentTick {
		return SpectatorFrames{}, ErrInvalidBattle
	}
	ctx, span := tracing.StartSpan(ctx, "battlefield.api.spectator_frames",
		attribute.String("battlefield.battle_id", run.ID),
		attribute.Int("battlefield.attempt", attempt),
		attribute.Int64("battlefield.tick", int64(from)),
	)
	defer func() { tracing.EndSpan(span, err) }()
	end := from + min(run.CurrentTick-from, spectatorBatchSize-1)
	segment, err := s.replaySegment(ctx, run, from, end)
	if err != nil {
		return SpectatorFrames{}, err
	}
	states := make([]game.State, 0, end-from+1)
	for _, frame := range segment.Frames[from-segment.FromTick:] {
		states = append(states, frame.State)
	}
	return SpectatorFrames{BattleID: run.ID, Attempt: attempt, States: states}, nil
}

func (s *battleService) replaySegment(ctx context.Context, run *BattleRun, tick, end uint64) (BattleReplay, error) {
	frame, err := s.battles.GetReplayFrame(ctx, run.ID, run.Attempt, tick)
	if err != nil {
		return BattleReplay{}, err
	}
	match, err := game.RestoreMatch(run.ID, run.ScenarioSnapshot, run.RequestedTicks, frame.Checkpoint)
	if err != nil {
		return BattleReplay{}, fmt.Errorf("restore battle %q replay at tick %d: %w", run.ID, frame.Tick, err)
	}
	frames := []ReplayFrame{{Tick: frame.Tick, State: frame.Checkpoint.State, Events: frame.Events}}
	for current := frame.Tick; current < end && !match.Finished() && !match.DecisionWindowDue(); {
		if err := ctx.Err(); err != nil {
			return BattleReplay{}, err
		}
		transition, err := match.AdvanceWithPlans(nil)
		if err != nil {
			return BattleReplay{}, fmt.Errorf("re-simulate battle %q tick %d: %w", run.ID, current+1, err)
		}
		current = transition.Tick
		frames = append(frames, ReplayFrame{Tick: transition.Tick, State: transition.State, Events: transition.Events})
	}
	last := frames[len(frames)-1].Tick
	if tick > last {
		// A missing checkpoint left a gap; re-simulating across a window would need plans.
		return BattleReplay{}, fmt.Errorf("%w: battle %q has no checkpoint for tick %d", ErrReplayUnavailable, run.ID, tick)
	}
	replay := BattleReplay{BattleID: run.ID, Attempt: run.Attempt, FinalTick: run.CurrentTick, FromTick: frame.Tick, ToTick: last, Frames: frames}
	if last < run.CurrentTick {
		next := last + 1
		replay.NextTick = &next
	}
	return replay, nil
}
