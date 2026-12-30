-- Creates agent_tasks, the one queue for work that models do, with its rules: the AI stop
-- switch, the CLI slots and each group's run limit. Moves background generation onto it:
-- the game keeps the request and its draft, and the task holds the run and the answer.
-- Refuses to start while a battle, a decision or a background request is open, because a
-- run that began before cannot report afterwards. Work that was left open and that nothing
-- will finish is closed first.

-- +goose Up
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE battle_runs, battle_decisions, faction_background_generations IN SHARE ROW EXCLUSIVE MODE;
    -- An engine crash can leave the decisions of an earlier attempt open after the battle ends.
    UPDATE battle_decisions d SET status = 'failed', error_category = 'battle_stopped', lease_owner = NULL, lease_expires_at = NULL, resolved_at = now()
    FROM battle_runs r
    WHERE r.id = d.battle_id AND r.status NOT IN ('queued', 'running')
      AND d.status IN ('pending', 'running') AND (d.lease_expires_at IS NULL OR d.lease_expires_at <= now());
    -- A request whose time has passed is only closed when its owner looks at it.
    UPDATE faction_background_generations SET
        status = CASE status WHEN 'queued' THEN 'expired' ELSE 'failed' END,
        error_category = CASE status WHEN 'queued' THEN 'queue_timeout' ELSE 'timeout' END, finished_at = now()
    WHERE status IN ('queued', 'running') AND expires_at <= now();
    -- A CLI run holds its execution lease until it has reported, even after its work is closed.
    IF EXISTS (SELECT 1 FROM battle_runs WHERE status IN ('queued', 'running'))
       OR EXISTS (SELECT 1 FROM battle_decisions WHERE status IN ('pending', 'running'))
       OR EXISTS (SELECT 1 FROM faction_background_generations WHERE status IN ('queued', 'running'))
       OR EXISTS (SELECT 1 FROM agent_execution_leases WHERE expires_at > now()) THEN
        RAISE EXCEPTION 'let open battles, decisions and background requests finish, or stop them, before this migration';
    END IF;
END
$$;
-- +goose StatementEnd

CREATE TABLE agent_tasks (
    id uuid PRIMARY KEY,
    type text NOT NULL CHECK (type <> ''),
    priority integer NOT NULL DEFAULT 0,
    owner_id text NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    profile_id text NOT NULL,
    runtime text NOT NULL CHECK (runtime IN ('api', 'cli')),
    model_identifier text NOT NULL DEFAULT '',
    reasoning_effort text NOT NULL DEFAULT '',
    model_label text NOT NULL DEFAULT '',
    prompt_version text NOT NULL DEFAULT '',
    input jsonb NOT NULL DEFAULT '{}',
    run_group text NOT NULL DEFAULT '',
    run_limit integer CHECK (run_limit > 0),
    run_seconds integer NOT NULL CHECK (run_seconds > 0),
    finish_by timestamptz,
    expires_at timestamptz NOT NULL,
    worker_id text NOT NULL DEFAULT '',
    answer jsonb,
    invalid_answers integer NOT NULL DEFAULT 0,
    error_category text NOT NULL DEFAULT '',
    usage jsonb NOT NULL DEFAULT '{}',
    metadata jsonb NOT NULL DEFAULT '{}',
    traceparent text NOT NULL DEFAULT '',
    tracestate text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    claimed_at timestamptz,
    finished_at timestamptz,
    CONSTRAINT agent_tasks_answer_check CHECK ((status = 'succeeded') = (answer IS NOT NULL)),
    CONSTRAINT agent_tasks_run_limit_group_check CHECK ((run_group = '') = (run_limit IS NULL))
);
CREATE INDEX agent_tasks_queue_idx ON agent_tasks (priority DESC, created_at, id) WHERE status = 'queued';
CREATE INDEX agent_tasks_open_idx ON agent_tasks (expires_at) WHERE status IN ('queued', 'running');
CREATE INDEX agent_tasks_run_group_idx ON agent_tasks (run_group) WHERE run_group <> '' AND claimed_at IS NOT NULL;

-- A task that must not run is closed as it is created, so its creator can fall back at once.
-- +goose StatementBegin
CREATE FUNCTION admit_agent_task() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'queued' AND (
        NOT (SELECT ai_enabled FROM runtime_policy WHERE id)
        OR (NEW.run_group <> '' AND (SELECT count(*) FROM agent_tasks WHERE run_group = NEW.run_group AND claimed_at IS NOT NULL) >= NEW.run_limit)
    ) THEN
        NEW.status := 'failed';
        NEW.error_category := 'ai_disabled_or_budget';
        NEW.finished_at := now();
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER agent_task_admission BEFORE INSERT ON agent_tasks FOR EACH ROW EXECUTE FUNCTION admit_agent_task();

-- Every claim locks the policy row, so the stop switch, the CLI slots and the run limits
-- hold across all gateways.
-- +goose StatementBegin
CREATE FUNCTION start_agent_task() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE policy runtime_policy%ROWTYPE;
BEGIN
    IF OLD.status <> 'queued' OR NEW.status <> 'running' THEN RETURN NEW; END IF;
    SELECT * INTO policy FROM runtime_policy WHERE id FOR UPDATE;
    IF NOT policy.ai_enabled THEN RETURN NULL; END IF;
    IF NEW.run_group <> '' AND (SELECT count(*) FROM agent_tasks WHERE run_group = NEW.run_group AND claimed_at IS NOT NULL) >= NEW.run_limit THEN
        NEW.status := 'failed';
        NEW.error_category := 'run_limit';
        NEW.finished_at := now();
        NEW.claimed_at := NULL;
        NEW.worker_id := '';
        RETURN NEW;
    END IF;
    IF NEW.runtime = 'cli' THEN
        DELETE FROM agent_execution_leases WHERE expires_at <= now();
        IF (SELECT count(*) FROM agent_execution_leases WHERE id <> NEW.id) >= policy.cli_concurrency THEN RETURN NULL; END IF;
        INSERT INTO agent_execution_leases (id, expires_at) VALUES (NEW.id, NEW.expires_at + interval '5 seconds')
        ON CONFLICT (id) DO UPDATE SET expires_at = EXCLUDED.expires_at;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER agent_task_start BEFORE UPDATE OF status ON agent_tasks FOR EACH ROW EXECUTE FUNCTION start_agent_task();

-- A worker reports usage when its run has ended, which is when its CLI slot is free.
CREATE TRIGGER agent_task_end AFTER UPDATE OF usage ON agent_tasks FOR EACH ROW EXECUTE FUNCTION release_agent_execution();

DROP VIEW friend_ai_usage;
DROP TRIGGER gate_generation ON faction_background_generations;
DROP TRIGGER agent_generation_admission ON faction_background_generations;
DROP TRIGGER release_generation_execution ON faction_background_generations;

INSERT INTO agent_tasks (id, type, owner_id, status, profile_id, runtime, model_label, prompt_version, run_seconds, expires_at,
    worker_id, answer, invalid_answers, error_category, usage, metadata, created_at, claimed_at, finished_at)
SELECT id, 'faction_background', actor_id, CASE status WHEN 'expired' THEN 'failed' ELSE status END, profile_id, runtime, model_label,
    prompt_version, execution_seconds, expires_at, worker_id,
    CASE WHEN status = 'succeeded' THEN jsonb_build_object('background', background) END,
    submissions, error_category, usage, metadata, created_at, started_at, finished_at
FROM faction_background_generations;

DROP INDEX faction_generation_one_active;
DROP INDEX faction_generation_queue;
ALTER TABLE faction_background_generations
    DROP COLUMN profile_id, DROP COLUMN model_label, DROP COLUMN prompt_version, DROP COLUMN status, DROP COLUMN background,
    DROP COLUMN error_category, DROP COLUMN started_at, DROP COLUMN finished_at, DROP COLUMN expires_at, DROP COLUMN execution_seconds,
    DROP COLUMN worker_id, DROP COLUMN usage, DROP COLUMN metadata, DROP COLUMN submissions, DROP COLUMN runtime;

CREATE VIEW friend_ai_usage AS
SELECT r.owner_id AS identity, d.profile_id, d.created_at, d.usage FROM battle_decisions d JOIN battle_runs r ON r.id = d.battle_id
UNION ALL SELECT owner_id, profile_id, created_at, usage FROM agent_tasks;

GRANT SELECT, UPDATE (status, worker_id, claimed_at, finished_at, expires_at, answer, invalid_answers, error_category, usage, metadata, model_label)
    ON agent_tasks TO battlefield_ai_gateway;
REVOKE UPDATE ON faction_background_generations FROM battlefield_ai_gateway;

-- +goose Down
-- Backgrounds return to their own table. Tasks of any other type have no place to go back to.
-- +goose StatementBegin
DO $$
BEGIN
    LOCK TABLE agent_tasks, faction_background_generations IN SHARE ROW EXCLUSIVE MODE;
    IF EXISTS (SELECT 1 FROM agent_tasks WHERE type <> 'faction_background' OR status IN ('queued', 'running')) THEN
        RAISE EXCEPTION 'agent_tasks holds open tasks, or tasks of a type that the previous schema cannot store';
    END IF;
END
$$;
-- +goose StatementEnd

DROP VIEW friend_ai_usage;
ALTER TABLE faction_background_generations
    ADD COLUMN profile_id text, ADD COLUMN model_label text, ADD COLUMN prompt_version text,
    ADD COLUMN status text CHECK (status IN ('queued','running','succeeded','failed','expired')),
    ADD COLUMN background text NOT NULL DEFAULT '' CHECK (char_length(background) <= 1000),
    ADD COLUMN error_category text NOT NULL DEFAULT '',
    ADD COLUMN started_at timestamptz, ADD COLUMN finished_at timestamptz, ADD COLUMN expires_at timestamptz,
    ADD COLUMN execution_seconds integer CHECK (execution_seconds > 0),
    ADD COLUMN worker_id text NOT NULL DEFAULT '',
    ADD COLUMN usage jsonb NOT NULL DEFAULT '{}', ADD COLUMN metadata jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN submissions integer NOT NULL DEFAULT 0,
    ADD COLUMN runtime text NOT NULL DEFAULT 'cli' CHECK (runtime IN ('cli','api'));
UPDATE faction_background_generations g SET
    profile_id = t.profile_id, model_label = t.model_label, prompt_version = t.prompt_version,
    status = CASE WHEN t.error_category = 'queue_timeout' THEN 'expired' ELSE t.status END,
    background = COALESCE(t.answer->>'background', ''), error_category = t.error_category,
    started_at = t.claimed_at, finished_at = t.finished_at, expires_at = t.expires_at, execution_seconds = t.run_seconds,
    worker_id = t.worker_id, usage = t.usage, metadata = t.metadata, submissions = t.invalid_answers, runtime = t.runtime
FROM agent_tasks t WHERE t.id = g.id;
ALTER TABLE faction_background_generations
    ALTER COLUMN profile_id SET NOT NULL, ALTER COLUMN model_label SET NOT NULL, ALTER COLUMN prompt_version SET NOT NULL,
    ALTER COLUMN status SET NOT NULL, ALTER COLUMN expires_at SET NOT NULL, ALTER COLUMN execution_seconds SET NOT NULL;
CREATE UNIQUE INDEX faction_generation_one_active ON faction_background_generations(actor_id) WHERE status IN ('queued','running');
CREATE INDEX faction_generation_queue ON faction_background_generations(created_at) WHERE status='queued';
CREATE TRIGGER agent_generation_admission BEFORE UPDATE OF worker_id ON faction_background_generations FOR EACH ROW EXECUTE FUNCTION admit_agent_execution();
CREATE TRIGGER release_generation_execution AFTER UPDATE OF usage ON faction_background_generations FOR EACH ROW EXECUTE FUNCTION release_agent_execution();
CREATE TRIGGER gate_generation BEFORE INSERT ON faction_background_generations FOR EACH ROW EXECUTE FUNCTION gate_new_ai_job();
CREATE VIEW friend_ai_usage AS
 SELECT r.owner_id AS identity,d.profile_id,d.created_at,d.usage FROM battle_decisions d JOIN battle_runs r ON r.id=d.battle_id
 UNION ALL SELECT actor_id,profile_id,created_at,usage FROM faction_background_generations;
GRANT UPDATE ON faction_background_generations TO battlefield_ai_gateway;

DROP TABLE agent_tasks;
DROP FUNCTION start_agent_task;
DROP FUNCTION admit_agent_task;
