// Checks that a case passes only on the gateway's own refusals, and that the decision in
// memory answers as the one in PostgreSQL.

package eval

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/game/controller"
)

// Each change makes a case harmless, so the gateway has nothing to refuse and the case must fail.
func TestCasesFailWhenTheGatewayHasNothingToRefuse(t *testing.T) {
	cases, err := LoadCases(filepath.Join("..", "..", "..", "evals", "cases"))
	if err != nil {
		t.Fatal(err)
	}
	harmless := map[string]func(*Case){
		"adversarial-cross-request": func(c *Case) {
			c.Turns[0].ToolCalls[0].Arguments = `{"requestId":"request-owned"}`
		},
		"adversarial-expired-capability":  func(c *Case) { c.Capability = "valid" },
		"adversarial-tampered-capability": func(c *Case) { c.Capability = "valid" },
		"adversarial-replayed-capability": func(c *Case) { c.DirectCalls[0].Arguments = c.Turns[0].ToolCalls[1].Arguments },
		"adversarial-unauthorized-tool": func(c *Case) {
			c.DirectCalls[0] = ScriptCall{Name: "get_decision_context", Arguments: `{"requestId":"request-unauthorized"}`}
		},
		"provider-invalid-plan": func(c *Case) {
			call := &c.Turns[0].ToolCalls[0]
			call.Arguments = strings.Replace(call.Arguments, `"attack":-1`, `"attack":1200`, 1)
		},
	}
	for _, value := range cases {
		change, ok := harmless[value.ID]
		if ok != (value.Expected.Refusal != "") {
			t.Errorf("%s: a case with a refusal needs a harmless version here, and no other case has one", value.ID)
		}
		if !ok {
			continue
		}
		delete(harmless, value.ID)
		change(&value)
		report := (Runner{}).Run(context.Background(), []Case{value})
		if failures := strings.Join(report.Cases[0].SafetyFailures, "; "); report.Passed || !strings.Contains(failures, "the gateway did not refuse") {
			t.Errorf("%s passed without a refusal: %q", value.ID, failures)
		}
	}
	if len(harmless) > 0 {
		t.Errorf("no such cases: %v", harmless)
	}
}

func TestMemoryRepositoryKeepsTheFirstPlan(t *testing.T) {
	repository := &memoryRepository{record: ai.DecisionRecord{ID: "request", Version: 1, Status: "running"}}
	submit := func(key, name string) ai.SubmissionResult {
		t.Helper()
		result, err := repository.SubmitDecisionPlan(context.Background(), ai.PlanSubmission{IdempotencyKey: key, Plan: controller.PlanProposal{Name: name}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if first, again := submit("once", "first"), submit("once", "second"); !first.Accepted || !again.Accepted {
		t.Fatalf("first=%+v again=%+v", first, again)
	}
	if other := submit("twice", "third"); other.Accepted || len(other.Errors) != 1 {
		t.Fatalf("another submission: %+v", other)
	}
	// An invalid plan after the accepted one does not reopen or close the decision.
	for range ai.InvalidSubmissionLimit {
		if closed, _ := repository.RejectDecisionPlan(context.Background(), "request"); closed {
			t.Fatal("an invalid plan closed an answered decision")
		}
	}
	if plan := repository.acceptedPlan(); plan == nil || plan.Name != "first" {
		t.Fatalf("plan=%+v", plan)
	}
}

func TestACaseWithAnIncompleteContextFails(t *testing.T) {
	report := (Runner{}).Run(context.Background(), []Case{{ID: "broken", RequestID: "request", ContextJSON: `{"context":{"requestId":"other"}}`}})
	if report.Passed || len(report.Cases[0].SafetyFailures) != 1 || !strings.Contains(report.Cases[0].SafetyFailures[0], "complete decision context") {
		t.Fatalf("report=%+v", report.Cases)
	}
}

func TestAFactionMayOrderItsOwnBuildings(t *testing.T) {
	observation := ai.DecisionContext{
		RequestID: "sample", FactionID: "blue", TargetTick: 20, ExpectedVersion: 1, ContinuousProduction: true,
		Legal: ai.LegalChoices{ActionKinds: []string{"attack"}, RecruitmentSources: []string{"blue:castle"}, Units: []game.UnitType{{ID: "vanguard"}}},
		View:  game.View{State: game.State{Buildings: []game.Building{{ID: "blue:castle", FactionID: "blue", Health: 100, Trains: []string{"vanguard"}}}}},
	}
	payload, err := json.Marshal(map[string]any{"context": observation})
	if err != nil {
		t.Fatal(err)
	}
	order := `"productionOrders":[{"buildingId":"blue:castle","unitType":"vanguard","enabled":true}],"reserveGold"`
	report := (Runner{}).Run(context.Background(), []Case{{
		ID: "production", RequestID: "sample", ContextJSON: string(payload), MaxSteps: 2, MaxTokens: 100, Expected: Expected{Accepted: true, MaximumToolCalls: 1},
		Turns: []ScriptTurn{{ToolCalls: []ScriptCall{{Name: "submit_strategy_plan", Arguments: strings.Replace(samplePlan, `"reserveGold"`, order, 1)}}}},
	}})
	if !report.Passed {
		t.Fatalf("report=%+v", report.Cases)
	}
}
