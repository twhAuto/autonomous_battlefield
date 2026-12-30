// Checks that the decision task migration (00033) moves model runs onto tasks without losing
// anything, that its Down brings them back, and that both close or refuse open work.

package migrations_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const decisionTasksVersion = 33

func TestDecisionTasksMigrationMovesRunsAndBack(t *testing.T) {
	db, provider := schemaBefore(t, decisionTasksVersion)
	ctx := context.Background()
	const faction = "20000000-0000-4000-8000-000000000001"
	dbExec(t, db, `INSERT INTO battle_runs(id,scenario_id,scenario_digest,scenario_snapshot,requested_ticks,initial_state,current_state,status,owner_id,ai_executions,result)
		VALUES('00000000-0000-4000-8000-000000000001','s','d','{}',10,'{}','{}','completed','player',3,'{"winnerFactionId":"`+faction+`"}')`)
	const ran, notRun = "now()-interval '50 seconds', now()-interval '40 seconds', now()-interval '10 seconds'", "NULL, NULL, NULL"
	for n, d := range []struct {
		// decision holds the status, source, category, key, plan, usage and metadata; run holds
		// when its run was claimed, read its context and reported.
		controller, decision, run string
	}{
		{"model", `'accepted','','','key','{"name":"advance"}','{"requests":2,"inputTokens":7}','{"runtime":"cli","validationFailures":1}'`, ran},
		{"model", `'fallback','previous_plan','provider','','{"name":"hold"}','{"requests":1}','{"runtime":"cli"}'`, ran},
		{"model", `'fallback','scripted_fallback','decision_budget','','{"name":"hold"}','{}','{}'`, notRun},
		{"model", `'failed','','plan_not_submitted','',NULL,'{"requests":4}','{"validationFailures":2}'`, ran},
		{"model", `'accepted','retry_reuse','','','{"name":"reuse"}','{}','{}'`, notRun},
		{"scripted", `'accepted','','','30000000-0000-4000-8000-000000000005:scripted','{"name":"script"}','{}','{}'`, notRun},
		{"scripted", `'failed','','battle_stopped','',NULL,'{}','{}'`, notRun},
	} {
		dbExec(t, db, `INSERT INTO battle_decisions(id,battle_id,attempt,faction_id,target_tick,controller_type,profile_id,provider,runtime,model_identifier,reasoning_effort,
			prompt_version,tool_schema_version,observation,observation_hash,traceparent,tracestate,created_at,resolved_at,
			status,fallback_source,error_category,idempotency_key,resolved_plan,usage,provider_metadata,claimed_at,context_served_at,runner_completed_at)
			VALUES($1,'00000000-0000-4000-8000-000000000001',1,'`+faction+`',$2,$3,'profile','provider','api','model','low','v','v','{"seen":true}','h','parent','state',
			now()-interval '1 minute',now()-interval '20 seconds',`+d.decision+`,`+d.run+`)`, fmt.Sprintf("30000000-0000-4000-8000-%012d", n), n, d.controller)
	}
	const all, runs, evaluation = `SELECT * FROM battle_decisions`, `SELECT id, ai_executions FROM battle_runs`, `SELECT * FROM battle_controller_evaluation`
	decisions, counted, evaluated := rowsAsJSON(t, db, all), rowsAsJSON(t, db, runs), rowsAsJSON(t, db, evaluation)

	if _, err := provider.UpTo(ctx, decisionTasksVersion); err != nil {
		t.Fatal(err)
	}
	requireRows := func(what, query string, want ...string) {
		t.Helper()
		if got := rowsAsJSON(t, db, query); !slices.Equal(got, want) {
			t.Errorf("%s:\n%s\nwant:\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	requireRows("tasks", `SELECT right(id::text, 1) AS a, status, answer, invalid_answers AS invalid, error_category AS category, usage->'requests' AS requests, metadata AS meta,
			claimed_at IS NOT NULL AS ran FROM agent_tasks
		WHERE type = 'battle_decision' AND owner_id = 'player' AND profile_id = 'profile' AND runtime = 'api' AND model_identifier = 'model' AND reasoning_effort = 'low'
			AND model_label = 'model' AND prompt_version = 'v' AND traceparent = 'parent' AND tracestate = 'state' AND finished_at IS NOT NULL
			AND (claimed_at IS NULL) = (reported_at IS NULL) AND (claimed_at IS NULL) = (context_served_at IS NULL)`,
		`{"a": "0", "ran": true, "meta": {"runtime": "cli"}, "answer": {"plan": {"name": "advance"}, "idempotencyKey": "key"}, "status": "succeeded", "invalid": 1, "category": "", "requests": 2}`,
		`{"a": "1", "ran": true, "meta": {"runtime": "cli"}, "answer": null, "status": "failed", "invalid": 0, "category": "provider", "requests": 1}`,
		`{"a": "2", "ran": false, "meta": {}, "answer": null, "status": "failed", "invalid": 0, "category": "run_limit", "requests": null}`,
		`{"a": "3", "ran": true, "meta": {}, "answer": null, "status": "failed", "invalid": 2, "category": "no_submission", "requests": 4}`)
	requireRows("decisions", `SELECT right(id::text, 1) AS a, status, resolved_plan->>'name' AS plan FROM battle_decisions`,
		`{"a": "0", "plan": "advance", "status": "accepted"}`, `{"a": "1", "plan": "hold", "status": "fallback"}`, `{"a": "2", "plan": "hold", "status": "fallback"}`,
		`{"a": "3", "plan": null, "status": "pending"}`, `{"a": "4", "plan": "reuse", "status": "accepted"}`, `{"a": "5", "plan": "script", "status": "accepted"}`,
		`{"a": "6", "plan": null, "status": "pending"}`)
	requireRows("evaluation", evaluation, evaluated...)
	requireRows("usage", `SELECT identity, profile_id, usage->'requests' AS requests FROM friend_ai_usage`,
		`{"identity": "player", "requests": 1, "profile_id": "profile"}`, `{"identity": "player", "requests": 2, "profile_id": "profile"}`,
		`{"identity": "player", "requests": 4, "profile_id": "profile"}`, `{"identity": "player", "requests": null, "profile_id": "profile"}`)

	if _, err := provider.DownTo(ctx, decisionTasksVersion-1); err != nil {
		t.Fatal(err)
	}
	requireRows("decisions after the way back", all, decisions...)
	requireRows("executions after the way back", runs, counted...)
	requireRows("evaluation after the way back", evaluation, evaluated...)
	requireRows("tasks after the way back", `SELECT id FROM agent_tasks`)
}

const taskRow = `INSERT INTO agent_tasks(id,type,owner_id,profile_id,runtime,run_seconds,status,expires_at)
	VALUES('40000000-0000-4000-8000-000000000001','summary','writer','p','api',60,%s)`

func TestDecisionTasksMigrationClosesAbandonedWork(t *testing.T) {
	db, provider := schemaBefore(t, decisionTasksVersion)
	for _, statement := range []string{
		fmt.Sprintf(battleRow, `'completed'`), fmt.Sprintf(decisionRow, `'pending',NULL,NULL`), fmt.Sprintf(decisionRow, `'running','worker',now()-interval '1 second'`),
		fmt.Sprintf(taskRow, `'queued',now()-interval '1 second'`),
	} {
		dbExec(t, db, statement)
	}
	if _, err := provider.UpTo(context.Background(), decisionTasksVersion); err != nil {
		t.Fatal(err)
	}
	const stopped = `{"type": "battle_decision", "status": "failed", "error_category": "battle_stopped"}`
	if got, want := rowsAsJSON(t, db, `SELECT type, status, error_category FROM agent_tasks`),
		[]string{stopped, stopped, `{"type": "summary", "status": "failed", "error_category": "queue_timeout"}`}; !slices.Equal(got, want) {
		t.Errorf("tasks %v, want %v", got, want)
	}

	// The way back meets such work too, because only somebody who looks at a task closes it.
	dbExec(t, db, `DELETE FROM agent_tasks WHERE type = 'summary'`)
	dbExec(t, db, fmt.Sprintf(taskRow, `'running',now()-interval '1 second'`))
	if _, err := provider.DownTo(context.Background(), decisionTasksVersion-1); err != nil {
		t.Fatal(err)
	}
	if got, want := rowsAsJSON(t, db, `SELECT type, status, error_category FROM agent_tasks`), []string{`{"type": "summary", "status": "failed", "error_category": "timeout"}`}; !slices.Equal(got, want) {
		t.Errorf("tasks after the way back %v, want %v", got, want)
	}
}

func TestDecisionTasksMigrationRefusesOpenWork(t *testing.T) {
	const lease = `INSERT INTO agent_execution_leases(id,expires_at) VALUES('40000000-0000-4000-8000-000000000001',now()+interval '1 minute')`
	openTask := fmt.Sprintf(taskRow, `'queued',now()+interval '1 minute'`)
	up := map[string][]string{
		"battle":                 {fmt.Sprintf(battleRow, `'queued'`)},
		"decision":               {fmt.Sprintf(battleRow, `'stopped'`), fmt.Sprintf(decisionRow, `'running','worker',now()+interval '1 minute'`)},
		"task":                   {openTask},
		"run without its report": {lease},
	}
	for name, seed := range up {
		t.Run(name, func(t *testing.T) {
			requireRefusal(t, seed, decisionTasksVersion-1, decisionTasksVersion, "let open battles, decisions and tasks finish")
		})
	}
	delete(up, "decision") // an open decision of the new version is an open task
	for name, seed := range up {
		t.Run(name+" on the way back", func(t *testing.T) {
			requireRefusal(t, seed, decisionTasksVersion, decisionTasksVersion-1, "let open battles and tasks finish")
		})
	}
}

// requireRefusal checks that work seeded at one version keeps the schema there.
func requireRefusal(t *testing.T, seed []string, from, to int64, reason string) {
	t.Helper()
	db, provider := schemaBefore(t, from+1)
	ctx := context.Background()
	for _, statement := range seed {
		dbExec(t, db, statement)
	}
	move := provider.UpTo
	if to < from {
		move = provider.DownTo
	}
	if _, err := move(ctx, to); err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("moved to version %d: %v", to, err)
	}
	if version, err := provider.GetDBVersion(ctx); err != nil || version != from {
		t.Fatalf("version %d after a refusal: %v", version, err)
	}
}
