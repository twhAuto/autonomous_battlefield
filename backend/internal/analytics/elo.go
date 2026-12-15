// Elo replays completed results in completion order. The history references each
// controller by index so the full profile only travels once per response.
package analytics

import (
	"math"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
)

const (
	StartingElo = 1500
	eloK        = 32
)

// EloResult is the small part of a completed battle needed for rating.
type EloResult struct {
	ID, RulesVersion string
	Controllers      [2]game.ControllerConfig
	Score            float64 // First side's score: 1 for a win, 0.5 for a draw, 0 for a loss.
	Fallback         bool
}

type EloChange struct {
	Controller int     `json:"controller"`
	Before     float64 `json:"before"`
	After      float64 `json:"after"`
}

type EloMatch struct {
	BattleID     string       `json:"battleId"`
	RulesVersion string       `json:"rulesVersion"`
	Fallback     bool         `json:"fallback"`
	Score        float64      `json:"score"`
	Sides        [2]EloChange `json:"sides"`
}

type EloHistory struct {
	Controllers         []Controller `json:"controllers"`
	Matches             []EloMatch   `json:"matches"`
	SelfPlay            int          `json:"selfPlay"`
	ExcludedForFallback int          `json:"excludedForFallback"`
}

type EloReplay struct {
	History         EloHistory
	ratings         map[Controller]float64
	indices         map[Controller]int
	excludeFallback bool
	battleID        string
}

func NewEloReplay(excludeFallback bool, battleID string) *EloReplay {
	return &EloReplay{
		History: EloHistory{Controllers: []Controller{}, Matches: []EloMatch{}},
		ratings: make(map[Controller]float64), indices: make(map[Controller]int),
		excludeFallback: excludeFallback, battleID: battleID,
	}
}

func (e *EloReplay) rating(c Controller) float64 {
	if rating, ok := e.ratings[c]; ok {
		return rating
	}
	return StartingElo
}

func (e *EloReplay) index(c Controller) int {
	if i, ok := e.indices[c]; ok {
		return i
	}
	i := len(e.History.Controllers)
	e.History.Controllers = append(e.History.Controllers, c)
	e.indices[c] = i
	return i
}

func eloDelta(first, second, score float64) float64 {
	expected := 1 / (1 + math.Pow(10, (second-first)/400))
	return eloK * (score - expected)
}

// Apply always updates both ratings from the same pre-match pair. A single-battle
// lookup needs earlier outcomes but only retains the requested battle's changes.
func (e *EloReplay) Apply(b EloResult) {
	record := e.battleID == "" || e.battleID == b.ID
	a, z := controllerOf(b.Controllers[0]), controllerOf(b.Controllers[1])
	if a == z {
		if record {
			e.History.SelfPlay++
		}
		return
	}
	if e.excludeFallback && b.Fallback {
		if record {
			e.History.ExcludedForFallback++
		}
		return
	}
	first, second := e.rating(a), e.rating(z)
	delta := eloDelta(first, second, b.Score)
	e.ratings[a], e.ratings[z] = first+delta, second-delta
	if record {
		e.History.Matches = append(e.History.Matches, EloMatch{
			BattleID: b.ID, RulesVersion: b.RulesVersion, Fallback: b.Fallback, Score: b.Score,
			Sides: [2]EloChange{
				{Controller: e.index(a), Before: first, After: e.ratings[a]},
				{Controller: e.index(z), Before: second, After: e.ratings[z]},
			},
		})
	}
}
