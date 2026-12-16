package analytics

import (
	"math"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
)

func TestEloUnevenOpponents(t *testing.T) {
	for _, test := range []struct{ first, second, score, want float64 }{
		{1500, 1500, 1, 16}, {1500, 1500, 0.5, 0},
		{1700, 1300, 1, 32.0 / 11}, {1700, 1300, 0, -320.0 / 11},
		{1300, 1700, 0.5, 144.0 / 11}, {1300, 1700, 1, 320.0 / 11},
		{2300, 1500, 1, 32.0 / 101},
	} {
		if got := eloDelta(test.first, test.second, test.score); math.Abs(got-test.want) > 1e-9 {
			t.Errorf("%+v: delta %f", test, got)
		}
	}
}

func TestEloReplayEligibilityAndPrecision(t *testing.T) {
	model := game.ControllerConfig{Type: "model", ProfileID: "p", ModelIdentifier: "m", ReasoningEffort: "low"}
	high := model
	high.ReasoningEffort = "high"
	scripted := game.ControllerConfig{Type: "scripted"}
	replay := NewEloReplay(true, "")
	play := func(a, b game.ControllerConfig, score float64, fallback bool) {
		replay.Apply(EloResult{Controllers: [2]game.ControllerConfig{a, b}, Score: score, Fallback: fallback})
	}
	play(model, model, 1, false)
	play(scripted, game.ControllerConfig{}, 0, false)
	play(high, model, 1, true)
	play(model, scripted, 1, false)
	play(scripted, model, 0.5, false)
	play(high, model, 0, false)
	h := replay.History
	if h.SelfPlay != 2 || h.ExcludedForFallback != 1 || len(h.Controllers) != 3 || len(h.Matches) != 3 {
		t.Fatalf("unexpected history %+v", h)
	}
	first, draw, last := h.Matches[0], h.Matches[1], h.Matches[2]
	if first.Sides[0].After != 1516 || first.Sides[1].After != 1484 || draw.Sides[0].Before != 1484 || draw.Sides[0].After <= 1484 {
		t.Fatalf("incorrect win or draw %+v", h)
	}
	if draw.Sides[0].After+draw.Sides[1].After != 3000 || last.Sides[1].Before != draw.Sides[1].After || math.Round(last.Sides[1].Before) == last.Sides[1].Before {
		t.Fatalf("rounded or non-zero-sum ratings %+v", h)
	}
	if h.Controllers[last.Sides[0].Controller].ReasoningEffort != "high" || last.Sides[0].Before != 1500 || last.Sides[0].After >= 1500 {
		t.Fatalf("distinct model did not start fresh %+v", h)
	}
}
