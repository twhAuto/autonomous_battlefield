package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	battleservice "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/service"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
)

type contextService struct {
	*fakeBattleService
	err     error
	args    []any
	context *battleservice.DecisionObservation
}

func (s *contextService) GetDecisionContext(_ context.Context, battleID, requestID string, attempt int) (battleservice.SavedDecisionContext, error) {
	s.args = []any{battleID, requestID, attempt}
	return battleservice.SavedDecisionContext{RequestID: requestID, BattleID: battleID, Attempt: attempt, Context: s.context}, s.err
}

func TestContextRoute(t *testing.T) {
	for _, tc := range []struct {
		query  string
		err    error
		status int
	}{
		{"2", nil, 200}, {"", nil, 400}, {"bad", nil, 400}, {"0", nil, 400},
		{"2", battleservice.ErrInvalidBattle, 400}, {"2", ai.ErrDecisionNotFound, 404}, {"2", errors.New("private DB error"), 500},
	} {
		t.Run(tc.query+http.StatusText(tc.status), func(t *testing.T) {
			service := &contextService{fakeBattleService: &fakeBattleService{}, err: tc.err}
			response := httptest.NewRecorder()
			newTestRouter(t, service).ServeHTTP(response, httptest.NewRequest("GET", "/v1/battles/"+testBattleID+"/decisions/"+testRequestID+"/context?attempt="+tc.query, nil))
			if response.Code != tc.status {
				t.Fatalf("%d: %s", response.Code, response.Body.String())
			}
			if tc.status == 200 && (service.args[0] != testBattleID || service.args[1] != testRequestID || service.args[2] != 2) {
				t.Fatal(service.args)
			}
			if strings.Contains(response.Body.String(), "private DB error") {
				t.Fatal("leaked error")
			}
		})
	}
	response := httptest.NewRecorder()
	newTestRouter(t, &fakeBattleService{}).ServeHTTP(response, httptest.NewRequest("GET", "/v1/battles/"+testBattleID+"/decisions/"+testRequestID+"/context?attempt=2", nil))
	if response.Code != 404 {
		t.Fatal(response.Code)
	}
}

// The router compares the body with the API contract, which must allow the largest saved plan.
func TestContextWithASavedObservationFollowsTheContract(t *testing.T) {
	orders := make([]controller.ProductionOrder, controller.MaximumProductionOrders)
	for i := range orders {
		orders[i] = controller.ProductionOrder{BuildingID: fmt.Sprintf("a:barracks:%d", i), UnitType: "vanguard", Enabled: true}
	}
	service := &contextService{fakeBattleService: &fakeBattleService{}, context: &battleservice.DecisionObservation{
		FactionName: "Saved name",
		View:        game.View{State: game.State{BattleID: testBattleID, Tick: 8}, Map: game.Map{Rows: []string{"..."}}, VisiblePositions: []game.Position{}},
		Legal:       ai.LegalChoices{ActionKinds: []string{"attack"}, Units: []game.UnitType{{ID: "vanguard", Cost: 35}}},
		ActivePlan:  controller.PlanProposal{Name: "saved", ProductionOrders: &orders},
		Memory:      []ai.FactionMemoryEntry{{}},
	}}
	response := httptest.NewRecorder()
	newTestRouter(t, service).ServeHTTP(response, httptest.NewRequest("GET", "/v1/battles/"+testBattleID+"/decisions/"+testRequestID+"/context?attempt=2", nil))
	if response.Code != http.StatusOK || strings.Count(response.Body.String(), "a:barracks:") != len(orders) {
		t.Fatalf("%d: %s", response.Code, response.Body.String())
	}
}

func TestParticipantProfileUsesBattleSnapshot(t *testing.T) {
	run := &battleservice.BattleRun{
		ScenarioSnapshot: game.Scenario{
			Factions: []game.FactionSetup{{ID: "a", Name: "Historical name", Background: "Historical background", Doctrine: "Historical doctrine"}, {ID: "legacy", Name: "Legacy"}},
		},
	}
	data, err := json.Marshal(battleResponse(run, ""))
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Participants []struct{ Background, Doctrine, Name string }
	}
	if err := json.Unmarshal(data, &response); err != nil {
		t.Fatal(err)
	}
	if response.Participants[0].Background != "Historical background" || response.Participants[0].Doctrine != "Historical doctrine" || response.Participants[0].Name != "Historical name" ||
		response.Participants[1].Background != "" {
		t.Fatalf("%s", data)
	}
}
