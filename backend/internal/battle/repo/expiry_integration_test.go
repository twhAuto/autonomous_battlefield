package repo

import (
	"errors"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/battle/queue"
)

func TestExpireBattlesAgainstPostgres(t *testing.T) {
	b := newDecisionBench(t)
	for _, test := range []struct {
		name        string
		status      string
		paused, old bool
	}{
		{"old paused queued", "queued", true, true}, {"old queued", "queued", false, true},
		{"old paused running", "running", true, true}, {"old running", "running", false, true},
		{"recent paused running", "running", true, false}, {"recent paused queued", "queued", true, false},
		{"completed", "completed", false, true}, {"stopped", "stopped", false, true}, {"failed", "failed", false, true},
	} {
		id := b.battle(nil)
		age := "30 minutes"
		if test.old {
			age = "61 minutes"
		}
		b.exec(`UPDATE battle_runs SET status=$2, paused=$3, created_at=now()-$4::interval,
			lease_owner=CASE WHEN $2='running' THEN lease_owner END,
			lease_expires_at=CASE WHEN $2='running' THEN lease_expires_at END WHERE id=$1`, id, test.status, test.paused, age)
		for range 2 {
			if err := b.engine.ExpireBattles(b.ctx); err != nil {
				t.Fatal(err)
			}
		}
		if test.old && (test.status == "queued" || test.status == "running") {
			b.requireExpired(test.name, id)
			continue
		}
		if run, err := b.api.GetBattle(b.ctx, id); err != nil || run.Status != test.status || run.Paused != test.paused {
			t.Errorf("%s: unaffected battle changed: %v", test.name, err)
		}
	}
}

func (b *decisionBench) requireExpired(name, id string) {
	b.Helper()
	run, err := b.api.GetBattle(b.ctx, id)
	if err != nil {
		b.Fatal(err)
	}
	if run.Status != "failed" || run.ErrorCode == nil || *run.ErrorCode != "battle_timeout" || run.Paused {
		b.Errorf("%s: %s, code %v, paused %t", name, run.Status, run.ErrorCode, run.Paused)
	}
	if err := b.engine.HeartbeatBattle(b.ctx, queue.Lease{BattleID: id, Attempt: 1, Owner: "engine"}, time.Minute); !errors.Is(err, queue.ErrLeaseLost) {
		b.Errorf("%s: stale lease: %v", name, err)
	}
}
