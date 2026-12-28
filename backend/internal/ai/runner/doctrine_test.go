// Checks both API and CLI runners receive the faction doctrine and identity instructions.

package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/prompts"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

type doctrineProvider struct {
	t *testing.T
	turnProvider
}

func (p *doctrineProvider) NextTurn(ctx context.Context, request agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	if !strings.Contains(request.Messages[0].Content, `"doctrine":"Protect income"`) || request.SystemPrompt != prompts.System {
		p.t.Fatal("API doctrine missing")
	}
	return p.turnProvider.NextTurn(ctx, request)
}
func TestDoctrineReachesAPIRunner(t *testing.T) {
	result, err := (APIRunner{Provider: &doctrineProvider{t: t}, Connector: fakeConnector{&fakeToolSession{}}}).Run(
		context.Background(),
		ai.DecisionSession{RequestID: "request", Doctrine: "Protect income", Profile: agents.ModelProfile{MaxSteps: 3}},
	)
	if err != nil || !result.Accepted {
		t.Fatalf("%+v %v", result, err)
	}
}

type doctrineExecutor struct{ t *testing.T }

func (e doctrineExecutor) Run(_ context.Context, _ string, args []string, _ []string, _ string) ([]byte, error) {
	if !strings.Contains(strings.Join(args, " "), `"doctrine":"Protect income"`) {
		e.t.Fatal("CLI doctrine missing")
	}
	return []byte(`{"type":"turn.completed"}`), nil
}
func TestDoctrineReachesCLIRunner(t *testing.T) {
	_, err := (CLIRunner{Provider: "codex-cli", Executor: doctrineExecutor{t}}).Run(context.Background(), ai.DecisionSession{RequestID: "request", Doctrine: "Protect income"})
	if err != nil {
		t.Fatal(err)
	}
}

type identityProvider struct {
	t *testing.T
	turnProvider
}

func (p *identityProvider) NextTurn(ctx context.Context, request agents.ModelTurnRequest) (agents.ModelTurnResult, error) {
	if !strings.Contains(request.Messages[0].Content, `"name":"Northwind"`) || !strings.Contains(request.Messages[0].Content, `"background":"Old roots"`) ||
		!strings.Contains(request.Messages[0].Content, `"doctrine":"Protect income"`) {
		p.t.Fatal("API identity missing")
	}
	return p.turnProvider.NextTurn(ctx, request)
}

type identityExecutor struct{ t *testing.T }

func (e identityExecutor) Run(_ context.Context, _ string, args, _ []string, _ string) ([]byte, error) {
	text := strings.Join(args, " ")
	for _, want := range []string{`"name":"Northwind"`, `"background":"Old roots"`, `"doctrine":"Protect income"`} {
		if !strings.Contains(text, want) {
			e.t.Fatal("CLI identity missing", want)
		}
	}
	return []byte(`{"type":"turn.completed"}`), nil
}
func TestIdentityReachesBothRunners(t *testing.T) {
	session := ai.DecisionSession{RequestID: "request", FactionName: "Northwind", Background: "Old roots", Doctrine: "Protect income", Profile: agents.ModelProfile{MaxSteps: 3}}
	result, err := (APIRunner{Provider: &identityProvider{t: t}, Connector: fakeConnector{&fakeToolSession{}}}).Run(context.Background(), session)
	if err != nil || !result.Accepted {
		t.Fatal(result, err)
	}
	_, err = (CLIRunner{Provider: "codex-cli", Executor: identityExecutor{t}}).Run(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
}
