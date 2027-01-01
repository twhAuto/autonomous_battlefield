// Checks generation claims against the shared CLI capacity: a claimed job holds its slot
// until Finish, battle decisions share the slots and go first, and the AI kill switch stops
// new work.

package repo

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/jobs"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/generation"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres/postgrestest"
)

// decide creates the task of a battle decision, with its engine still waiting for the plan.
func decide(t *testing.T, p services, id string) {
	t.Helper()
	task := tasks.New{ID: id, Type: jobs.DecisionType, Priority: jobs.DecisionPriority, ProfileID: "decisions", Runtime: "cli", StartWithin: time.Minute, RunWithin: time.Minute}
	if _, err := tasks.NewStore(postgrestest.As(t, p.owner, "battlefield_engine")).Create(context.Background(), task); err != nil {
		t.Fatal(err)
	}
}

func claimDecision(t *testing.T, p services, id string) {
	t.Helper()
	task, err := tasks.NewStore(p.gateway.db).Claim(context.Background(), tasks.Worker{ID: "vm", Runtime: "cli", Types: []string{jobs.DecisionType}, ProfileIDs: []string{"decisions"}})
	if err != nil || task.ID != id {
		t.Fatalf("claimed decision %q, want %q: %v", task.ID, id, err)
	}
}

const decisionID = "10000000-0000-4000-8000-000000000001"

func TestGlobalCLISlotHeldUntilWorkerCompletion(t *testing.T) {
	p := database(t)
	sqlExec(t, p, "UPDATE runtime_policy SET cli_concurrency=1")
	ctx := context.Background()
	c := generation.DefaultConfig()
	first := admit(t, p, "one", "a", c)
	second := admit(t, p, "two", "a", c)
	mustClaim(t, p, first.ID)
	if _, e := claim(p, c.ProfileID); !errors.Is(e, tasks.ErrNone) {
		t.Fatalf("second CLI started: %v", e)
	}
	if ok, e := p.gateway.Submit(ctx, first.ID, "A valid background"); e != nil || !ok {
		t.Fatal(ok, e)
	}
	if _, e := claim(p, c.ProfileID); !errors.Is(e, tasks.ErrNone) {
		t.Fatalf("submission released slot too early: %v", e)
	}
	finish(t, p, first.ID, tasks.Report{})
	mustClaim(t, p, second.ID)
	sqlExec(t, p, "UPDATE runtime_policy SET ai_enabled=false")
	if _, _, e := p.Admit(ctx, "third", "a", draft, c, writer); !errors.Is(e, generation.ErrLimited) {
		t.Fatalf("kill switch admitted work: %v", e)
	}
}

// A battle waits for its plans and a player can wait for a background, so a worker that serves
// both takes the decision first, however long the background has been waiting.
func TestDecisionsGoBeforeWaitingGenerations(t *testing.T) {
	p := database(t)
	c := generation.DefaultConfig()
	background := admit(t, p, "one", "a", c)
	decide(t, p, decisionID)
	worker := tasks.Worker{ID: "vm", Runtime: "cli", Types: []string{generation.TaskType, jobs.DecisionType}, ProfileIDs: []string{c.ProfileID, "decisions"}}
	for _, want := range []string{decisionID, background.ID} {
		if task, err := tasks.NewStore(p.gateway.db).Claim(context.Background(), worker); err != nil || task.ID != want {
			t.Fatalf("claimed %q, want %q: %v", task.ID, want, err)
		}
	}
}

func TestFourSharedCLISlotsAcrossConcurrentClaims(t *testing.T) {
	p := database(t)
	c := generation.DefaultConfig()
	decide(t, p, decisionID)
	claimDecision(t, p, decisionID)
	for i := range 6 {
		admit(t, p, fmt.Sprintf("actor-%d", i), "a", c)
	}
	var wg sync.WaitGroup
	results := make(chan error, 6)
	for range 6 {
		wg.Go(func() {
			_, err := claim(p, c.ProfileID)
			results <- err
		})
	}
	wg.Wait()
	close(results)
	claimed := 0
	for err := range results {
		if err == nil {
			claimed++
		} else if !errors.Is(err, tasks.ErrNone) {
			t.Fatal(err)
		}
	}
	if claimed != 3 {
		t.Fatalf("generation claimed %d slots alongside one battle; want 3", claimed)
	}
	if ok, err := tasks.NewStore(p.gateway.db).Answer(context.Background(), decisionID, "plan"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := claim(p, c.ProfileID); !errors.Is(err, tasks.ErrNone) {
		t.Fatalf("accepted plan prematurely released capacity: %v", err)
	}
	finish(t, p, decisionID, tasks.Report{})
	if _, err := claim(p, c.ProfileID); err != nil {
		t.Fatalf("completion did not release capacity: %v", err)
	}
	sqlExec(t, p, `UPDATE agent_execution_leases SET expires_at=now()-interval '1 second'`)
	if _, err := claim(p, c.ProfileID); err != nil {
		t.Fatalf("expired leases blocked capacity: %v", err)
	}
	sqlExec(t, p, `UPDATE runtime_policy SET ai_enabled=false`)
	if _, err := claim(p, c.ProfileID); !errors.Is(err, tasks.ErrNone) {
		t.Fatalf("disabled AI admitted work: %v", err)
	}
}
