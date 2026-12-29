// Checks the replay route parses its tick, hides event payloads from Players without
// mutating the segment, and maps replay failures to stable statuses.

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	battleservice "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/identity/authn"
)

const replayRouteBattleID = "7f22e693-bacd-46bb-b942-64fa613cd388"

func replayRequest(t *testing.T, battles *fakeBattleService, query string, role authn.Role) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	NewHandler(battles).RegisterRoutes(mux)
	request := httptest.NewRequest(http.MethodGet, "/v1/battles/"+replayRouteBattleID+"/replay"+query, nil)
	request = request.WithContext(authn.WithActor(context.Background(), authn.Actor{ID: "viewer", Role: role}))
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)
	return response
}

func TestBattleReplayRouteHidesEventPayloadsFromPlayers(t *testing.T) {
	next := uint64(10)
	segment := battleservice.BattleReplay{BattleID: replayRouteBattleID, Attempt: 1, FinalTick: 60, ToTick: 9, NextTick: &next, Frames: []battleservice.ReplayFrame{
		{Tick: 0, State: game.State{BattleID: replayRouteBattleID}, Events: []game.Event{{Sequence: 1, Type: "plan_applied", Data: map[string]any{"name": "secret-plan"}}}},
	}}
	for role, wantPayload := range map[authn.Role]bool{authn.Player: false, authn.Tester: true, authn.Admin: true} {
		battles := &fakeBattleService{replay: segment}
		response := replayRequest(t, battles, "?tick=7", role)
		if response.Code != http.StatusOK || battles.replayTick != 7 {
			t.Fatalf("%s: status=%d tick=%d body=%s", role, response.Code, battles.replayTick, response.Body.String())
		}
		var body battleservice.BattleReplay
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if got := body.Frames[0].Events[0].Data["name"] == "secret-plan"; got != wantPayload || body.NextTick == nil || *body.NextTick != 10 {
			t.Fatalf("%s: payload=%v body=%s", role, got, response.Body.String())
		}
		if segment.Frames[0].Events[0].Data["name"] != "secret-plan" {
			t.Fatal("player projection mutated the service segment")
		}
	}
}

func TestBattleReplayRouteDefaultsAndValidatesTick(t *testing.T) {
	battles := &fakeBattleService{replayTick: 99}
	if response := replayRequest(t, battles, "", authn.Tester); response.Code != http.StatusOK || battles.replayTick != 0 {
		t.Fatalf("default tick: status=%d tick=%d", response.Code, battles.replayTick)
	}
	for _, query := range []string{"?tick=-1", "?tick=soon"} {
		if response := replayRequest(t, &fakeBattleService{}, query, authn.Tester); response.Code != http.StatusBadRequest {
			t.Fatalf("%s: status=%d", query, response.Code)
		}
	}
}

func TestBattleReplayRouteMapsErrors(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
		code   apierror.ErrorCode
	}{
		{battleservice.ErrReplayUnavailable, http.StatusConflict, apierror.CodeConflict},
		{battleservice.ErrBattleNotFound, http.StatusNotFound, apierror.CodeNotFound},
		{battleservice.ErrInvalidBattle, http.StatusBadRequest, apierror.CodeInvalidRequest},
		{authn.ErrForbidden, http.StatusForbidden, apierror.CodePermissionDenied},
		{errors.New("restore failed"), http.StatusInternalServerError, apierror.CodeInternal},
	} {
		response := replayRequest(t, &fakeBattleService{err: test.err}, "?tick=3", authn.Tester)
		if response.Code != test.status || envelopeOf(t, response).Code != test.code {
			t.Fatalf("%v: status=%d body=%s", test.err, response.Code, response.Body.String())
		}
	}
}

func TestSpectatorRoute(t *testing.T) {
	for _, test := range []struct {
		query  string
		err    error
		status int
	}{
		{"?attempt=2&fromTick=9", nil, 200},
		{"?attempt=0&fromTick=9", nil, 400},
		{"?attempt=1", nil, 400},
		{"?fromTick=0", nil, 400},
		{"?attempt=2&fromTick=-1", nil, 400},
		{"?attempt=2&fromTick=9", battleservice.ErrReplayUnavailable, 409},
		{"?attempt=2&fromTick=9", battleservice.ErrBattleNotFound, 404},
	} {
		battles := &fakeBattleService{err: test.err}
		mux := http.NewServeMux()
		NewHandler(battles).RegisterRoutes(mux)
		request := httptest.NewRequest(http.MethodGet, "/v1/battles/"+replayRouteBattleID+"/spectator"+test.query, nil)
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != test.status {
			t.Fatalf("%s: status=%d body=%s", test.query, response.Code, response.Body)
		}
		if response.Code == http.StatusOK {
			var body battleservice.SpectatorFrames
			if err := json.Unmarshal(
				response.Body.Bytes(),
				&body,
			); err != nil || body.BattleID != replayRouteBattleID || battles.spectatorAttempt != 2 || battles.replayTick != 9 || len(body.States) != 1 || body.States[0].Tick != 9 ||
				response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("spectator response: %s", response.Body)
			}
		}
	}
}
