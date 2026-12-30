-- Moves battle decisions onto agent_tasks. The game keeps what it asked, which model it
-- chose and the plan it played; the task with the same ID holds the run and the answer.
-- Scripted decisions and plans reused after a retry ran no model, so they get no task.
-- Refuses to start while a battle, a decision or a task is open, as 00032 does, because a
-- run that began before cannot report afterwards.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE battle_runs, battle_decisions, agent_tasks IN SHARE ROW EXCLUSIVE MODE;
    -- An engine crash can leave the decisions of an earlier attempt open after the battle ends.
    UPDATE battle_decisions d SET status = 'failed', error_category = 'battle_stopped', lease_owner = NULL, lease_expires_at = NULL, resolved_at = now()
    FROM battle_runs r
    WHERE r.id = d.battle_id AND r.status NOT IN ('queued', 'running')
      AND d.status IN ('pending', 'running') AND (d.lease_expires_at IS NULL OR d.lease_expires_at <= now());
    -- A task whose time has passed is only closed when somebody looks at it.
    UPDATE agent_tasks SET status = 'failed', finished_at = now(),
        error_category = CASE status WHEN 'queued' THEN 'queue_timeout' ELSE 'timeout' END
    WHERE status IN ('queued', 'running') AND expires_at <= now();
    -- A CLI run holds its execution lease until it has reported, even after its work is closed.
    IF EXISTS (SELECT 1 FROM battle_runs WHERE status IN ('queued', 'running'))
       OR EXISTS (SELECT 1 FROM battle_decisions WHERE status IN ('pending', 'running'))
       OR EXISTS (SELECT 1 FROM agent_tasks WHERE status IN ('queued', 'running'))
       OR EXISTS (SELECT 1 FROM agent_execution_leases WHERE expires_at > now()) THEN
        RAISE EXCEPTION 'let open battles, decisions and tasks finish, or stop them, before this migration';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE agent_tasks ADD COLUMN context_served_at timestamptz, ADD COLUMN reported_at timestamptz;

-- A plan accepted from a model has no fallback source; a reused one always names its source.
-- How long an old run was allowed to take was never stored, so these rows state the shipped
-- ai.decisionTimeout.
INSERT INTO agent_tasks (id, type, priority, owner_id, status, profile_id, runtime, model_identifier, reasoning_effort, model_label,
    prompt_version, run_seconds, expires_at, answer, invalid_answers, error_category, usage, metadata, traceparent, tracestate,
    created_at, claimed_at, context_served_at, finished_at, reported_at)
SELECT d.id, 'battle_decision', 10, r.owner_id, CASE d.status WHEN 'accepted' THEN 'succeeded' ELSE 'failed' END,
    d.profile_id, d.runtime, d.model_identifier, d.reasoning_effort, d.model_identifier,
    d.prompt_version, 180, COALESCE(d.resolved_at, d.created_at),
    CASE WHEN d.status = 'accepted' THEN jsonb_build_object('idempotencyKey', d.idempotency_key, 'plan', d.resolved_plan) END,
    COALESCE((d.provider_metadata->>'validationFailures')::integer, 0),
    CASE d.error_category WHEN 'decision_budget' THEN 'run_limit' WHEN 'plan_not_submitted' THEN 'no_submission' ELSE d.error_category END,
    d.usage, d.provider_metadata - 'validationFailures', d.traceparent, d.tracestate,
    d.created_at, d.claimed_at, d.context_served_at, d.resolved_at, d.runner_completed_at
FROM battle_decisions d JOIN battle_runs r ON r.id = d.battle_id
WHERE d.controller_type = 'model' AND NOT (d.status = 'accepted' AND d.fallback_source <> '');

DROP VIEW friend_ai_usage;
DROP VIEW battle_controller_evaluation;
DROP TRIGGER gate_decision ON battle_decisions;
DROP TRIGGER agent_decision_admission ON battle_decisions;
DROP TRIGGER battle_decision_claim_time ON battle_decisions;
DROP TRIGGER release_decision_execution ON battle_decisions;
DROP FUNCTION gate_new_ai_job;
DROP FUNCTION admit_agent_execution;
DROP FUNCTION record_decision_claim_time;
DROP INDEX battle_decisions_agent_claim_idx;

-- A decision is pending until the engine has a plan for it. That a run failed is on its task.
ALTER TABLE battle_decisions DROP CONSTRAINT battle_decisions_status_check;
UPDATE battle_decisions SET status = 'pending' WHERE status = 'failed';
ALTER TABLE battle_decisions
    ADD CONSTRAINT battle_decisions_status_check CHECK (status IN ('pending', 'accepted', 'fallback')),
    ADD CONSTRAINT battle_decisions_plan_check CHECK ((status = 'pending') = (resolved_plan IS NULL)),
    DROP COLUMN error_category, DROP COLUMN usage, DROP COLUMN provider_metadata, DROP COLUMN idempotency_key,
    DROP COLUMN lease_owner, DROP COLUMN lease_expires_at, DROP COLUMN claimed_at, DROP COLUMN context_served_at, DROP COLUMN runner_completed_at;
ALTER TABLE battle_runs DROP COLUMN ai_executions;

CREATE VIEW battle_controller_evaluation AS
SELECT
    d.controller_type,
    CASE WHEN d.controller_type = 'scripted' THEN 'scripted' ELSE d.profile_id END AS profile_id,
    CASE WHEN d.controller_type = 'scripted' THEN 'scripted' ELSE d.provider END AS provider,
    CASE WHEN d.controller_type = 'scripted' THEN 'direct' ELSE d.runtime END AS runtime,
    count(*) AS decision_count,
    avg((d.status = 'fallback')::int) AS fallback_rate,
    avg((COALESCE(t.invalid_answers, 0) > 0)::int) AS invalid_plan_rate,
    avg(EXTRACT(epoch FROM (COALESCE(d.resolved_at, t.finished_at) - d.created_at)) * 1000) AS average_latency_ms,
    avg(COALESCE((t.usage->>'inputTokens')::bigint, 0)) AS average_input_tokens,
    avg(COALESCE((t.usage->>'outputTokens')::bigint, 0)) AS average_output_tokens,
    count(DISTINCT COALESCE(d.resolved_plan, t.answer->'plan')->>'name') AS production_diversity,
    avg((r.result->>'winnerFactionId' = d.faction_id::text)::int)
        FILTER (WHERE r.status = 'completed') AS win_rate
FROM battle_decisions d
JOIN battle_runs r ON r.id = d.battle_id
LEFT JOIN agent_tasks t ON t.id = d.id
GROUP BY d.controller_type, d.profile_id, d.provider, d.runtime;
GRANT SELECT ON battle_controller_evaluation TO battlefield_ai_gateway;

CREATE VIEW friend_ai_usage AS SELECT owner_id AS identity, profile_id, created_at, usage FROM agent_tasks;

GRANT UPDATE (context_served_at, reported_at) ON agent_tasks TO battlefield_ai_gateway;
REVOKE INSERT, UPDATE ON battle_decisions FROM battlefield_ai_gateway;
REVOKE ALL ON battle_runs FROM battlefield_ai_gateway;

-- +goose Down
-- Decisions take their run back. The execution counter of a battle is counted again from the
-- runs that have a claim time, which decisions from before 00018 lack.
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE battle_runs, battle_decisions, agent_tasks IN SHARE ROW EXCLUSIVE MODE;
    UPDATE agent_tasks SET status = 'failed', finished_at = now(),
        error_category = CASE status WHEN 'queued' THEN 'queue_timeout' ELSE 'timeout' END
    WHERE status IN ('queued', 'running') AND expires_at <= now();
    IF EXISTS (SELECT 1 FROM battle_runs WHERE status IN ('queued', 'running'))
       OR EXISTS (SELECT 1 FROM agent_tasks WHERE status IN ('queued', 'running'))
       OR EXISTS (SELECT 1 FROM agent_execution_leases WHERE expires_at > now()) THEN
        RAISE EXCEPTION 'let open battles and tasks finish, or stop them, before undoing this migration';
    END IF;
END
$$;
-- +goose StatementEnd

DROP VIEW friend_ai_usage;
DROP VIEW battle_controller_evaluation;
ALTER TABLE battle_runs ADD COLUMN ai_executions integer NOT NULL DEFAULT 0;
UPDATE battle_runs r SET ai_executions = runs.count
FROM (SELECT d.battle_id, count(*) FROM battle_decisions d JOIN agent_tasks t ON t.id = d.id WHERE t.claimed_at IS NOT NULL GROUP BY d.battle_id) runs
WHERE runs.battle_id = r.id;

ALTER TABLE battle_decisions
    DROP CONSTRAINT battle_decisions_status_check, DROP CONSTRAINT battle_decisions_plan_check,
    ADD COLUMN error_category text NOT NULL DEFAULT '',
    ADD COLUMN usage jsonb NOT NULL DEFAULT '{}', ADD COLUMN provider_metadata jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN idempotency_key text NOT NULL DEFAULT '',
    ADD COLUMN lease_owner text, ADD COLUMN lease_expires_at timestamptz,
    ADD COLUMN claimed_at timestamptz, ADD COLUMN context_served_at timestamptz, ADD COLUMN runner_completed_at timestamptz;
UPDATE battle_decisions d SET
    status = CASE WHEN d.status <> 'pending' THEN d.status WHEN t.status = 'succeeded' THEN 'accepted' ELSE 'failed' END,
    resolved_plan = COALESCE(d.resolved_plan, t.answer->'plan'), resolved_at = COALESCE(d.resolved_at, t.finished_at),
    error_category = CASE t.error_category WHEN 'run_limit' THEN 'decision_budget' WHEN 'no_submission' THEN 'plan_not_submitted'
        WHEN 'queue_timeout' THEN 'timeout' ELSE t.error_category END,
    usage = t.usage, idempotency_key = COALESCE(t.answer->>'idempotencyKey', ''),
    provider_metadata = t.metadata || CASE WHEN t.invalid_answers > 0 THEN jsonb_build_object('validationFailures', t.invalid_answers) ELSE '{}' END,
    claimed_at = t.claimed_at, context_served_at = t.context_served_at, runner_completed_at = t.reported_at
FROM agent_tasks t WHERE t.id = d.id;
UPDATE battle_decisions SET idempotency_key = id || ':scripted' WHERE controller_type = 'scripted' AND status = 'accepted' AND fallback_source = '';
-- Only a scripted decision that its battle abandoned has neither a plan nor a task.
UPDATE battle_decisions SET status = 'failed', error_category = 'battle_stopped' WHERE status = 'pending';
ALTER TABLE battle_decisions
    ADD CONSTRAINT battle_decisions_status_check CHECK (status IN ('pending', 'running', 'accepted', 'fallback', 'failed')),
    ADD CONSTRAINT battle_decisions_check CHECK ((lease_owner IS NULL) = (lease_expires_at IS NULL));
DELETE FROM agent_tasks WHERE type = 'battle_decision';
ALTER TABLE agent_tasks DROP COLUMN context_served_at, DROP COLUMN reported_at;

CREATE INDEX battle_decisions_agent_claim_idx ON battle_decisions (status, lease_expires_at, created_at, id)
    WHERE controller_type = 'model' AND status IN ('pending', 'running');

-- +goose StatementBegin
CREATE FUNCTION gate_new_ai_job() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE enabled boolean; budget integer;
BEGIN
 SELECT ai_enabled,decision_executions INTO enabled,budget FROM runtime_policy WHERE id;
 IF TG_TABLE_NAME='battle_decisions' THEN
  IF NEW.controller_type='model' AND NEW.status='pending' AND (NOT enabled OR (SELECT ai_executions>=budget AND NOT decision_budget_exempt FROM battle_runs WHERE id=NEW.battle_id)) THEN
   NEW.status:='failed'; NEW.error_category:='ai_disabled_or_budget'; NEW.resolved_at:=now();
  END IF;
 ELSIF NOT enabled THEN RAISE EXCEPTION 'AI temporarily disabled' USING ERRCODE='P0429'; END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION admit_agent_execution() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE p runtime_policy%ROWTYPE; is_cli boolean; count_used integer;
BEGIN
 IF NEW.status <> 'running' THEN RETURN NEW; END IF;
 SELECT * INTO p FROM runtime_policy WHERE id FOR UPDATE;
 IF NOT p.ai_enabled THEN RETURN NULL; END IF;
 DELETE FROM agent_execution_leases WHERE expires_at<=now();
 is_cli := NEW.runtime='cli';
 IF is_cli AND (SELECT count(*) FROM agent_execution_leases WHERE expires_at>now() AND id<>NEW.id) >= p.cli_concurrency THEN RETURN NULL; END IF;
 IF TG_TABLE_NAME='battle_decisions' THEN
  UPDATE battle_runs SET ai_executions=ai_executions+1 WHERE id=NEW.battle_id AND (ai_executions<p.decision_executions OR decision_budget_exempt) RETURNING ai_executions INTO count_used;
  IF count_used IS NULL THEN
   NEW.status:='failed'; NEW.error_category:='decision_budget'; NEW.resolved_at:=now(); NEW.lease_owner:=NULL; NEW.lease_expires_at:=NULL;
  END IF;
 END IF;
 IF NEW.status='running' AND is_cli THEN
  INSERT INTO agent_execution_leases(id,expires_at) VALUES(NEW.id,CASE WHEN TG_TABLE_NAME='battle_decisions' THEN (to_jsonb(NEW)->>'lease_expires_at')::timestamptz ELSE (to_jsonb(NEW)->>'expires_at')::timestamptz END + interval '5 seconds') ON CONFLICT(id) DO UPDATE SET expires_at=EXCLUDED.expires_at;
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION record_decision_claim_time() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status = 'running' AND (OLD.status <> 'running' OR NEW.lease_expires_at IS DISTINCT FROM OLD.lease_expires_at) THEN
  NEW.claimed_at := clock_timestamp();
  NEW.context_served_at := NULL;
  NEW.runner_completed_at := NULL;
 END IF;
 RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER gate_decision BEFORE INSERT ON battle_decisions FOR EACH ROW EXECUTE FUNCTION gate_new_ai_job();
CREATE TRIGGER agent_decision_admission BEFORE UPDATE OF lease_owner ON battle_decisions FOR EACH ROW EXECUTE FUNCTION admit_agent_execution();
CREATE TRIGGER battle_decision_claim_time BEFORE UPDATE ON battle_decisions FOR EACH ROW EXECUTE FUNCTION record_decision_claim_time();
CREATE TRIGGER release_decision_execution AFTER UPDATE OF usage ON battle_decisions FOR EACH ROW EXECUTE FUNCTION release_agent_execution();

CREATE VIEW battle_controller_evaluation AS
SELECT
    d.controller_type,
    CASE WHEN d.controller_type = 'scripted' THEN 'scripted' ELSE d.profile_id END AS profile_id,
    CASE WHEN d.controller_type = 'scripted' THEN 'scripted' ELSE d.provider END AS provider,
    CASE WHEN d.controller_type = 'scripted' THEN 'direct' ELSE d.runtime END AS runtime,
    count(*) AS decision_count,
    avg((d.status = 'fallback')::int) AS fallback_rate,
    avg((COALESCE((d.provider_metadata->>'validationFailures')::integer, 0) > 0)::int) AS invalid_plan_rate,
    avg(EXTRACT(epoch FROM (d.resolved_at - d.created_at)) * 1000) AS average_latency_ms,
    avg(COALESCE((d.usage->>'inputTokens')::bigint, 0)) AS average_input_tokens,
    avg(COALESCE((d.usage->>'outputTokens')::bigint, 0)) AS average_output_tokens,
    count(DISTINCT d.resolved_plan->>'name') AS production_diversity,
    avg((r.result->>'winnerFactionId' = d.faction_id::text)::int)
        FILTER (WHERE r.status = 'completed') AS win_rate
FROM battle_decisions d
JOIN battle_runs r ON r.id = d.battle_id
GROUP BY d.controller_type, d.profile_id, d.provider, d.runtime;
CREATE VIEW friend_ai_usage AS
SELECT r.owner_id AS identity, d.profile_id, d.created_at, d.usage FROM battle_decisions d JOIN battle_runs r ON r.id = d.battle_id
UNION ALL SELECT owner_id, profile_id, created_at, usage FROM agent_tasks;

GRANT SELECT ON battle_controller_evaluation TO battlefield_ai_gateway;
GRANT INSERT, UPDATE ON battle_decisions TO battlefield_ai_gateway;
GRANT SELECT (id, ai_executions, decision_budget_exempt), UPDATE (ai_executions) ON battle_runs TO battlefield_ai_gateway;
