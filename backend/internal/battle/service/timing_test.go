package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/faction"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
)

func TestBattleTimingValidation(t *testing.T) {
	for _, duration := range []string{"", "invalid", "0s", "-1s", "99ms", "11s", "99999999999999999999h"} {
		t.Run(duration, func(t *testing.T) {
			scenario := game.Scenario{}
			if err := applyBattleTiming(&scenario, CreateBattleInput{TickDuration: &duration}); !errors.Is(err, ErrInvalidBattle) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestBattleTimingRejectsInvalidIntervals(t *testing.T) {
	for _, interval := range []uint64{0, 101, ^uint64(0)} {
		scenario := game.Scenario{}
		if err := applyBattleTiming(&scenario, CreateBattleInput{DecisionIntervalTicks: &interval}); !errors.Is(err, ErrInvalidBattle) {
			t.Fatalf("interval %d: error = %v", interval, err)
		}
	}
}

func TestBattleTimingAcceptsBounds(t *testing.T) {
	for _, duration := range []string{"100ms", "10s"} {
		for _, interval := range []uint64{1, 100} {
			scenario := game.Scenario{}
			if err := applyBattleTiming(&scenario, CreateBattleInput{TickDuration: &duration, DecisionIntervalTicks: &interval}); err != nil {
				t.Fatal(err)
			}
			want, _ := time.ParseDuration(duration)
			if scenario.TickDuration != want || uint64(scenario.DecisionIntervalTicks) != interval {
				t.Fatalf("timing = %v/%v", scenario.TickDuration, scenario.DecisionIntervalTicks)
			}
		}
	}
}

func TestCreateBattleFreezesTimingAndRejectsChangedRetry(t *testing.T) {
	repo := &fakeBattleRepo{}
	factions := &battleFactionRepo{factions: map[string]*faction.Faction{
		serviceParticipantIDs[0]: {ID: serviceParticipantIDs[0], Name: "North"},
		serviceParticipantIDs[1]: {ID: serviceParticipantIDs[1], Name: "South"},
	}}
	catalog := &fakeScenarioCatalog{resolved: game.Scenario{ID: "castle-siege-v1"}}
	svc := NewService(repo, factions, catalog, 1000, Options{})
	ctx := authn.WithActor(context.Background(), authn.Actor{ID: "admin", Role: authn.Admin})
	input := CreateBattleInput{ID: "7f22e693-bacd-46bb-b942-64fa613cd388", ScenarioID: "castle-siege-v1", Participants: scriptedParticipants(), TickCount: 100}
	defaults, err := svc.CreateBattle(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	duration, interval := "500ms", uint64(5)
	input.TickDuration, input.DecisionIntervalTicks = &duration, &interval
	run, err := svc.CreateBattle(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := repo.created.ScenarioSnapshot
	if snapshot.TickDuration != 500*time.Millisecond || snapshot.DecisionIntervalTicks != 5 || run.ScenarioDigest == defaults.ScenarioDigest {
		t.Fatalf("timing/digest not frozen: %#v", run)
	}
	if catalog.resolved.TickDuration != defaults.ScenarioSnapshot.TickDuration || catalog.resolved.DecisionIntervalTicks != 10 {
		t.Fatal("catalog defaults changed")
	}
	match, err := game.NewMatch(run.ID, snapshot, input.TickCount)
	if err != nil || match.TickDuration() != 500*time.Millisecond || match.Scenario().DecisionIntervalTicks != 5 {
		t.Fatalf("restored match does not use timing: %v", err)
	}
	repo.run, repo.createErr = run, ErrBattleAlreadyExists
	duration = "0.5s"
	if _, err := svc.CreateBattle(ctx, input); err != nil {
		t.Fatalf("equivalent retry: %v", err)
	}
	interval = 10
	if _, err := svc.CreateBattle(ctx, input); !errors.Is(err, ErrBattleAlreadyExists) {
		t.Fatalf("changed retry: %v", err)
	}
	duration = "0s"
	if _, err := svc.CreateBattle(ctx, input); !errors.Is(err, ErrInvalidBattle) {
		t.Fatalf("invalid override: %v", err)
	}
}

func TestSmoothSpectatorSeparatesEngineAndViewerTiming(t *testing.T) {
	for _, test := range []struct {
		name     string
		selected string
		want     time.Duration
	}{
		{"map default", "", 2 * time.Second},
		{"quarter second", "250ms", 250 * time.Millisecond},
		{"half second", "500ms", 500 * time.Millisecond},
		{"slow display", "5s", 5 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenario := serviceTestScenario([2]FactionIdentity{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}})
			scenario.TickDuration = 2 * time.Second
			input := CreateBattleInput{SmoothSpectator: true}
			if test.selected != "" {
				input.TickDuration = &test.selected
			}
			if err := applyBattleTiming(&scenario, input); err != nil {
				t.Fatal(err)
			}
			match, err := game.NewMatch("smooth", scenario, 10)
			if err != nil {
				t.Fatal(err)
			}
			if match.TickDuration() != 0 || match.Scenario().SpectatorTickDuration != test.want {
				t.Fatalf("engine interval %v, viewer interval %v", match.TickDuration(), match.Scenario().SpectatorTickDuration)
			}
		})
	}
}

func TestSmoothSpectatorKeepsValidationAndDistinctDigests(t *testing.T) {
	var digests = map[string]bool{}
	for _, test := range []struct {
		duration string
		smooth   bool
	}{{"1s", true}, {"2s", true}, {"1s", false}} {
		scenario := game.Scenario{}
		if err := applyBattleTiming(&scenario, CreateBattleInput{TickDuration: &test.duration, SmoothSpectator: test.smooth}); err != nil {
			t.Fatal(err)
		}
		digest, err := ScenarioDigest(scenario)
		if err != nil || digests[digest] {
			t.Fatalf("digest %q, err %v", digest, err)
		}
		digests[digest] = true
	}
	invalid := "0s"
	if err := applyBattleTiming(&game.Scenario{}, CreateBattleInput{TickDuration: &invalid, SmoothSpectator: true}); !errors.Is(err, ErrInvalidBattle) {
		t.Fatalf("invalid duration accepted: %v", err)
	}
}
