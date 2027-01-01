// Checks battle HTTP responses, controls, perspectives, profile/decision reads, and event-
// cursor validation and fuzzing.

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	battleservice "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/apierror"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/httpapi"
	"github.com/twhAuto/autonomous_battlefield/backend/test/apicontract/openapitest"
)

// newTestRouter serves the battle routes and checks each exchange against openapi.yaml.
func newTestRouter(t *testing.T, battles battleservice.Service) http.Handler {
	t.Helper()
	return openapitest.Handler(t, httpapi.NewRouter(NewHandler(battles)))
}

const (
	testBattleID  = "7f22e693-bacd-46bb-b942-64fa613cd388"
	testRequestID = "5b0f7a52-58f5-4a5e-9f0e-0f4f0f6f2b11"
	testLeagueID  = "9d7a1d2c-6c43-4cf8-9a6e-0c5a1f3b2e10"
)

// testScenario has the map that every scenario carries.
var testScenario = game.Scenario{Map: testMap}

var testMap = game.Map{Kind: "hex", Width: 1, Height: 1, Rows: []string{"."}}

func TestCreateBattleReturnsAccepted(t *testing.T) {
	battles := &fakeBattleService{run: &battleservice.BattleRun{ID: "7f22e693-bacd-46bb-b942-64fa613cd388", Status: "queued", ScenarioSnapshot: testScenario}}
	router := newTestRouter(t, battles)
	request := httptest.NewRequest(http.MethodPost, "/v1/battles", bytes.NewBufferString(`{
		"id":"7f22e693-bacd-46bb-b942-64fa613cd388",
		"scenarioId":"skirmish-v1",
		"participants":[
			{"factionId":"4db8d152-1e04-4d10-8824-859c6ed72878","controller":{"type":"scripted"}},
			{"factionId":"41ac3a2f-3371-4de1-b0f6-70600fcd9052","controller":{"type":"scripted"}}
		],
		"tickCount":100, "tickDuration":"500ms", "smoothSpectator":true, "decisionIntervalTicks":5
	}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusAccepted)
	}
	if response.Header().Get("Location") != "/v1/battles/7f22e693-bacd-46bb-b942-64fa613cd388" {
		t.Fatalf("Location = %q", response.Header().Get("Location"))
	}
	if !battles.createInput.SmoothSpectator || battles.createInput.TickDuration == nil || *battles.createInput.TickDuration != "500ms" || battles.createInput.DecisionIntervalTicks == nil ||
		*battles.createInput.DecisionIntervalTicks != 5 {
		t.Fatalf("timing input = %#v", battles.createInput)
	}
	if battles.createInput.TickCount != 100 || battles.createInput.ScenarioID != "skirmish-v1" {
		t.Fatalf("create input = %#v", battles.createInput)
	}
}

func TestListScenariosReturnsCatalog(t *testing.T) {
	battles := &fakeBattleService{scenarios: []battleservice.ScenarioSummary{{
		ID: "skirmish-v1", RulesVersion: "1", TickDuration: "0s", DecisionIntervalTicks: 10, Map: testMap,
	}}}
	router := newTestRouter(t, battles)
	request := httptest.NewRequest(http.MethodGet, "/v1/scenarios", nil)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	var body struct {
		Scenarios []battleservice.ScenarioSummary `json:"scenarios"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.Scenarios) != 1 || body.Scenarios[0].ID != "skirmish-v1" {
		t.Fatalf("scenarios = %#v", body.Scenarios)
	}
}

func FuzzEventCursorQuery(f *testing.F) {
	f.Add("0", "100", "1", "false")
	f.Add("-1", "nope", "-2", "wat")
	f.Fuzz(func(t *testing.T, after, limit, attempt, latest string) {
		if len(after)+len(limit)+len(attempt)+len(latest) > 4096 {
			t.Skip()
		}
		battles := &fakeBattleService{}
		handler := NewHandler(battles)
		request := httptest.NewRequest(http.MethodGet, "/v1/battles/id/events?after="+
			url.QueryEscape(after)+"&limit="+url.QueryEscape(limit)+"&attempt="+
			url.QueryEscape(attempt)+"&latest="+url.QueryEscape(latest), nil)
		request.SetPathValue("id", "7f22e693-bacd-46bb-b942-64fa613cd388")
		response := httptest.NewRecorder()
		handler.ListEvents(response, request)
		if response.Code < 100 || response.Code > 599 {
			t.Fatalf("invalid HTTP status %d", response.Code)
		}
	})
}

func TestListsSafeModelProfilesAndDecisionHistory(t *testing.T) {
	battles := &fakeBattleService{
		profiles: []agents.ModelProfile{
			{ID: "openai", DisplayName: "OpenAI", Provider: "openai", Runtime: "api", Scope: "cluster", Available: true},
			{ID: "unfinished", DisplayName: "No runtime or scope", UnavailableReason: "invalid profile configuration"},
		},
		history: []battleservice.DecisionHistory{{RequestID: testRequestID, FactionID: "faction", Status: "accepted", ControllerType: "model"}},
	}
	router := newTestRouter(t, battles)
	profiles := httptest.NewRecorder()
	router.ServeHTTP(profiles, httptest.NewRequest(http.MethodGet, "/v1/model-profiles", nil))
	if profiles.Code != http.StatusOK || !strings.Contains(profiles.Body.String(), "openai") || !strings.Contains(profiles.Body.String(), "unfinished") {
		t.Fatalf("profiles=%d %s", profiles.Code, profiles.Body.String())
	}
	decisions := httptest.NewRecorder()
	router.ServeHTTP(decisions, httptest.NewRequest(http.MethodGet, "/v1/battles/7f22e693-bacd-46bb-b942-64fa613cd388/decisions?attempt=1", nil))
	if decisions.Code != http.StatusOK || !strings.Contains(decisions.Body.String(), "accepted") {
		t.Fatalf("decisions=%d %s", decisions.Code, decisions.Body.String())
	}
}

func TestGetBattleReturnsStatusAndParticipants(t *testing.T) {
	battles := &fakeBattleService{run: &battleservice.BattleRun{
		ID:         "7f22e693-bacd-46bb-b942-64fa613cd388",
		ScenarioID: "skirmish-v1",
		Status:     "running",
		Attempt:    1,
		ScenarioSnapshot: game.Scenario{
			Map:      testMap,
			Factions: []game.FactionSetup{{ID: "faction-a", Name: "A", Controller: game.ControllerConfig{Type: "scripted"}}, {ID: "faction-b", Name: "B", Controller: game.ControllerConfig{Type: "scripted"}}},
		},
	}}
	handler := newTestRouter(t, battles)
	request := httptest.NewRequest(http.MethodGet, "/v1/battles/7f22e693-bacd-46bb-b942-64fa613cd388", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	var body struct {
		Status       string `json:"status"`
		Participants []struct {
			ID         string                `json:"id"`
			Controller game.ControllerConfig `json:"controller"`
		} `json:"participants"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Status != "running" || len(body.Participants) != 2 || body.Participants[0].Controller.Type != "scripted" {
		t.Fatalf("body = %#v", body)
	}
}

func TestGetBattleShowsItsLeagueOnlyWhenPresent(t *testing.T) {
	group := "B"
	run := &battleservice.BattleRun{ID: "7f22e693-bacd-46bb-b942-64fa613cd388", Status: "running", ScenarioSnapshot: testScenario}
	read := func() map[string]any {
		request := httptest.NewRequest(http.MethodGet, "/v1/battles/"+run.ID, nil)
		response := httptest.NewRecorder()
		newTestRouter(t, &fakeBattleService{run: run}).ServeHTTP(response, request)
		var body map[string]any
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		return body
	}
	if _, present := read()["league"]; present {
		t.Fatal("battle outside a league reports one")
	}
	run.League = &battleservice.BattleLeague{ID: testLeagueID, Name: "Autumn cup", FixtureID: testLeagueID, Stage: "group", Group: &group, Round: 2, Tie: 2}
	if league, _ := read()["league"].(map[string]any); league["name"] != "Autumn cup" || league["group"] != "B" || league["round"] != 2.0 || league["match"] != "losers" {
		t.Fatalf("league = %v", league)
	}
	run.League = &battleservice.BattleLeague{ID: testLeagueID, Name: "Autumn cup", FixtureID: testLeagueID, Stage: "final", Round: 1, Tie: 1}
	if league, _ := read()["league"].(map[string]any); league["stage"] != "final" || league["match"] != nil {
		t.Fatalf("knockout league = %v", league)
	}
}

func TestStopBattleResponses(t *testing.T) {
	activeID := "7f22e693-bacd-46bb-b942-64fa613cd388"
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{name: "success", status: http.StatusOK},
		{name: "invalid", err: battleservice.ErrInvalidBattle, status: http.StatusBadRequest},
		{name: "missing", err: battleservice.ErrBattleNotFound, status: http.StatusNotFound},
		{name: "settled", err: battleservice.ErrBattleNotActive, status: http.StatusConflict},
		{name: "failure", err: errors.New("database"), status: http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			battles := &fakeBattleService{run: &battleservice.BattleRun{ID: activeID, Status: "stopped", Attempt: 1, ScenarioSnapshot: testScenario}, err: test.err}
			router := newTestRouter(t, battles)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/battles/"+activeID+"/stop", nil))
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
			if test.err == nil && (!battles.stopCalled || !strings.Contains(response.Body.String(), "stopped")) {
				t.Fatalf("stop called=%t body=%s", battles.stopCalled, response.Body.String())
			}
		})
	}
}

func TestPauseAndResumeBattleRoutes(t *testing.T) {
	activeID := "7f22e693-bacd-46bb-b942-64fa613cd388"
	battles := &fakeBattleService{run: &battleservice.BattleRun{ID: activeID, Status: "running", Paused: true, Attempt: 1, ScenarioSnapshot: testScenario}}
	router := newTestRouter(t, battles)

	pauseResponse := httptest.NewRecorder()
	router.ServeHTTP(pauseResponse, httptest.NewRequest(http.MethodPost, "/v1/battles/"+activeID+"/pause", nil))
	if pauseResponse.Code != http.StatusOK || !battles.pauseCalled || !strings.Contains(pauseResponse.Body.String(), `"paused":true`) {
		t.Fatalf("pause status=%d called=%t body=%s", pauseResponse.Code, battles.pauseCalled, pauseResponse.Body.String())
	}

	battles.run.Paused = false
	resumeResponse := httptest.NewRecorder()
	router.ServeHTTP(resumeResponse, httptest.NewRequest(http.MethodPost, "/v1/battles/"+activeID+"/resume", nil))
	if resumeResponse.Code != http.StatusOK || !battles.resumeCalled || !strings.Contains(resumeResponse.Body.String(), `"paused":false`) {
		t.Fatalf("resume status=%d called=%t body=%s", resumeResponse.Code, battles.resumeCalled, resumeResponse.Body.String())
	}
}

type perspectiveBattleService struct {
	*fakeBattleService
	view    game.View
	viewErr error
}

func (s *perspectiveBattleService) GetFactionView(context.Context, string, string) (game.View, error) {
	return s.view, s.viewErr
}

func TestGetFactionViewResponses(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{"success", nil, http.StatusOK},
		{"invalid", battleservice.ErrInvalidPerspective, http.StatusBadRequest},
		{"missing", battleservice.ErrBattleNotFound, http.StatusNotFound},
		{"failure", errors.New("database"), http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &perspectiveBattleService{fakeBattleService: &fakeBattleService{}, view: game.View{Map: testMap, VisiblePositions: []game.Position{}}, viewErr: test.err}
			handler := newTestRouter(t, service)
			request := httptest.NewRequest(http.MethodGet, "/v1/battles/7f22e693-bacd-46bb-b942-64fa613cd388/factions/faction/view", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status=%d", response.Code)
			}
		})
	}
}

func TestListBattleEventsParsesCursor(t *testing.T) {
	cursor := uint64(9)
	battles := &fakeBattleService{page: battleservice.BattleEventPage{
		Attempt: 2, NextCursor: &cursor,
		Events: []battleservice.StoredBattleEvent{{Attempt: 2, Sequence: 9, Tick: 3, Type: "opening_completed", Data: map[string]any{}, CreatedAt: time.Now()}},
	}}
	handler := newTestRouter(t, battles)
	request := httptest.NewRequest(http.MethodGet, "/v1/battles/7f22e693-bacd-46bb-b942-64fa613cd388/events?attempt=2&limit=25&latest=true", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}
	if battles.eventsAttempt == nil || *battles.eventsAttempt != 2 || battles.eventsAfter != 0 || battles.eventsLimit != 25 || !battles.eventsLatest {
		t.Fatalf("event arguments = attempt %v, after %d, limit %d, latest %t", battles.eventsAttempt, battles.eventsAfter, battles.eventsLimit, battles.eventsLatest)
	}
}

func envelopeOf(t *testing.T, response *httptest.ResponseRecorder) apierror.ErrorBody {
	t.Helper()
	var envelope struct {
		Error apierror.ErrorBody `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("response is not a JSON error envelope: %v (%q)", err, response.Body.String())
	}
	return envelope.Error
}

func TestBattleHandlerMapsErrors(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
		code   apierror.ErrorCode
	}{
		{name: "invalid", err: battleservice.ErrInvalidBattle, status: http.StatusBadRequest, code: apierror.CodeInvalidRequest},
		{name: "missing", err: battleservice.ErrBattleFactionMissing, status: http.StatusNotFound, code: apierror.CodeNotFound},
		{name: "incompatible", err: battleservice.ErrIncompatibleFaction, status: http.StatusUnprocessableEntity, code: apierror.CodeValidationFailed},
		// A duplicate identifier is distinguishable from other conflicts by its code.
		{name: "duplicate", err: battleservice.ErrBattleAlreadyExists, status: http.StatusConflict, code: apierror.CodeAlreadyExists},
		{name: "internal", err: errors.New("database unavailable"), status: http.StatusInternalServerError, code: apierror.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := newTestRouter(t, &fakeBattleService{err: tt.err})
			request := httptest.NewRequest(http.MethodPost, "/v1/battles", bytes.NewBufferString(`{}`))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tt.status {
				t.Fatalf("status = %d, want %d", response.Code, tt.status)
			}
			body := envelopeOf(t, response)
			if body.Code != tt.code {
				t.Fatalf("code = %q, want %q", body.Code, tt.code)
			}
			if body.Message == "" {
				t.Fatal("envelope message is empty")
			}
			// Internal failures report a generic message, never the underlying cause.
			if strings.Contains(response.Body.String(), "database unavailable") {
				t.Fatalf("response leaked the underlying cause: %q", response.Body.String())
			}
		})
	}
}

func TestCreateBattleRejectsMalformedBody(t *testing.T) {
	for _, body := range []string{
		"{",
		`{"participants":[{"factionId":"faction","controller":{"type":"model","profileId":"safe","provider":"attacker-controlled"}}]}`,
	} {
		handler := newTestRouter(t, &fakeBattleService{})
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/battles", bytes.NewBufferString(body)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
		}
	}
}

func TestGetBattleMapsMalformedID(t *testing.T) {
	handler := newTestRouter(t, &fakeBattleService{err: battleservice.ErrInvalidBattle})
	request := httptest.NewRequest(http.MethodGet, "/v1/battles/not-a-uuid", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestGetBattleMapsReadErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{name: "missing", err: battleservice.ErrBattleNotFound, status: http.StatusNotFound},
		{name: "internal", err: errors.New("database unavailable"), status: http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := newTestRouter(t, &fakeBattleService{err: test.err})
			request := httptest.NewRequest(http.MethodGet, "/v1/battles/id", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
		})
	}
}

func TestListEventsRejectsInvalidQueryParameters(t *testing.T) {
	for _, query := range []string{"limit=many", "after=-1", "attempt=many", "latest=sometimes"} {
		t.Run(query, func(t *testing.T) {
			handler := newTestRouter(t, &fakeBattleService{})
			request := httptest.NewRequest(http.MethodGet, "/v1/battles/id/events?"+query, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
			}
		})
	}
}

func TestListEventsMapsServiceErrorsAndDefaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{name: "invalid", err: battleservice.ErrInvalidBattle, status: http.StatusBadRequest},
		{name: "missing", err: battleservice.ErrBattleNotFound, status: http.StatusNotFound},
		{name: "internal", err: errors.New("database unavailable"), status: http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			service := &fakeBattleService{err: test.err}
			handler := newTestRouter(t, service)
			request := httptest.NewRequest(http.MethodGet, "/v1/battles/id/events", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
			if service.eventsLimit != 100 || service.eventsAfter != 0 || service.eventsAttempt != nil {
				t.Fatalf("defaults = attempt %v, after %d, limit %d", service.eventsAttempt, service.eventsAfter, service.eventsLimit)
			}
		})
	}
}

type fakeBattleService struct {
	historyInput     battleservice.BattleHistoryInput
	historyPage      battleservice.BattleHistoryPage
	rulesVersions    battleservice.RulesVersions
	run              *battleservice.BattleRun
	page             battleservice.BattleEventPage
	err              error
	createInput      battleservice.CreateBattleInput
	eventsAttempt    *int
	eventsAfter      uint64
	eventsLimit      int
	eventsLatest     bool
	scenarios        []battleservice.ScenarioSummary
	profiles         []agents.ModelProfile
	history          []battleservice.DecisionHistory
	stopCalled       bool
	pauseCalled      bool
	resumeCalled     bool
	replay           battleservice.BattleReplay
	replayTick       uint64
	spectatorAttempt int
	allowance        battleservice.Allowance
}

func (s *fakeBattleService) ListScenarios() []battleservice.ScenarioSummary { return s.scenarios }

func (s *fakeBattleService) BattleAllowance(context.Context) (battleservice.Allowance, error) {
	return s.allowance, s.err
}

// The base fake has no saved views or decision contexts; tests that need them embed
// it and override these methods.
func (s *fakeBattleService) GetFactionView(context.Context, string, string) (game.View, error) {
	return game.View{}, battleservice.ErrBattleNotFound
}
func (s *fakeBattleService) GetDecisionContext(context.Context, string, string, int) (battleservice.SavedDecisionContext, error) {
	return battleservice.SavedDecisionContext{}, ai.ErrDecisionNotFound
}
func (s *fakeBattleService) ListModelProfiles() []agents.ModelProfile { return s.profiles }
func (s *fakeBattleService) ListDecisionHistory(context.Context, string, int) ([]battleservice.DecisionHistory, error) {
	return s.history, s.err
}

func (s *fakeBattleService) CreateBattle(_ context.Context, input battleservice.CreateBattleInput) (*battleservice.BattleRun, error) {
	s.createInput = input
	return s.run, s.err
}

func (s *fakeBattleService) ValidateBattle(context.Context, battleservice.CreateBattleInput) error {
	return s.err
}

func (s *fakeBattleService) GetBattle(context.Context, string) (*battleservice.BattleRun, error) {
	return s.run, s.err
}

func (s *fakeBattleService) StopBattle(context.Context, string) (*battleservice.BattleRun, error) {
	s.stopCalled = true
	return s.run, s.err
}

func (s *fakeBattleService) PauseBattle(context.Context, string) (*battleservice.BattleRun, error) {
	s.pauseCalled = true
	return s.run, s.err
}

func (s *fakeBattleService) ResumeBattle(context.Context, string) (*battleservice.BattleRun, error) {
	s.resumeCalled = true
	return s.run, s.err
}

func (s *fakeBattleService) ListBattleEvents(_ context.Context, _ string, attempt *int, after uint64, limit int, latest bool) (battleservice.BattleEventPage, error) {
	s.eventsAttempt = attempt
	s.eventsAfter = after
	s.eventsLimit = limit
	s.eventsLatest = latest
	return s.page, s.err
}

func (s *fakeBattleService) GetSpectatorFrames(_ context.Context, id string, attempt int, tick uint64) (battleservice.SpectatorFrames, error) {
	s.spectatorAttempt = attempt
	s.replayTick = tick
	return battleservice.SpectatorFrames{BattleID: id, Attempt: attempt, States: []game.State{{Tick: tick}}}, s.err
}

func (s *fakeBattleService) GetBattleReplay(_ context.Context, _ string, tick uint64) (battleservice.BattleReplay, error) {
	s.replayTick = tick
	return s.replay, s.err
}

func (s *fakeBattleService) ListBattles(_ context.Context, input battleservice.BattleHistoryInput) (battleservice.BattleHistoryPage, error) {
	s.historyInput = input
	return s.historyPage, s.err
}

func (s *fakeBattleService) ListRulesVersions(context.Context) (battleservice.RulesVersions, error) {
	return s.rulesVersions, s.err
}

func TestGetAllowanceReturnsTheCallersAllowance(t *testing.T) {
	battles := &fakeBattleService{allowance: battleservice.Allowance{
		Limited: true, StartedToday: 2, DailyLimit: 5, Unfinished: 1, UnfinishedLimit: 1,
		ServiceUnfinished: 3, ServiceUnfinishedLimit: 4, ResetAt: time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC),
	}}
	response := httptest.NewRecorder()
	newTestRouter(t, battles).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/battles/allowance", nil))
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status = %d, Cache-Control = %q", response.Code, response.Header().Get("Cache-Control"))
	}
	want := `{"limited":true,"startedToday":2,"dailyLimit":5,"unfinished":1,"unfinishedLimit":1,"serviceUnfinished":3,"serviceUnfinishedLimit":4,"resetAt":"2026-11-03T00:00:00Z"}`
	if got := strings.TrimSpace(response.Body.String()); got != want {
		t.Fatalf("body = %s; want %s", got, want)
	}

	// An Admin's allowance omits the limits it is not subject to.
	battles.allowance = battleservice.Allowance{StartedToday: 7, ResetAt: battles.allowance.ResetAt}
	response = httptest.NewRecorder()
	newTestRouter(t, battles).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/battles/allowance", nil))
	want = `{"limited":false,"startedToday":7,"unfinished":0,"serviceUnfinished":0,"resetAt":"2026-11-03T00:00:00Z"}`
	if got := strings.TrimSpace(response.Body.String()); got != want {
		t.Fatalf("admin body = %s; want %s", got, want)
	}
}

func TestGetAllowanceHidesStorageErrors(t *testing.T) {
	battles := &fakeBattleService{err: errors.New("connection refused")}
	response := httptest.NewRecorder()
	newTestRouter(t, battles).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/battles/allowance", nil))
	if response.Code != http.StatusInternalServerError || strings.Contains(response.Body.String(), "connection refused") {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
}
