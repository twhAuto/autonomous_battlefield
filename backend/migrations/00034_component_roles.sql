-- Gives the API and the battle engine a role each, beside battlefield_ai_gateway, so every
-- process can sign in with the rights of its own component only. A role has no login:
-- operators grant it to one. Rights are listed table by table and never by default, so a
-- migration that adds a table also says who may use it.

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE component text;
BEGIN
    FOREACH component IN ARRAY ARRAY['battlefield_api', 'battlefield_engine'] LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = component) THEN
            EXECUTE format('CREATE ROLE %I NOLOGIN', component);
        END IF;
    END LOOP;
    EXECUTE format('GRANT USAGE ON SCHEMA %I TO battlefield_api, battlefield_engine, battlefield_ai_gateway', current_schema());
END
$$;
-- +goose StatementEnd

-- The API owns accounts, factions, leagues and settings.
GRANT SELECT, INSERT, UPDATE, DELETE ON factions, player_members TO battlefield_api;
GRANT SELECT, INSERT, UPDATE ON leagues, league_entrants, league_fixtures, people, faction_generation_accounts TO battlefield_api;
GRANT SELECT, INSERT ON faction_background_generations TO battlefield_api;
GRANT SELECT, UPDATE ON model_access_policy, player_membership_sync TO battlefield_api;
GRANT INSERT ON player_membership_audit TO battlefield_api;

-- The API creates a battle, and pauses or stops it. The engine plays it, and alone writes
-- its course and result.
GRANT SELECT,
    INSERT (id, scenario_id, scenario_digest, scenario_snapshot, requested_ticks, initial_state, current_state,
        traceparent, tracestate, owner_id, admission_exempt, tester_allowance, decision_budget_exempt),
    UPDATE (status, paused, lease_owner, lease_expires_at, completed_at, updated_at)
    ON battle_runs TO battlefield_api;
GRANT SELECT, UPDATE (status, attempt, current_tick, current_state, lease_owner, lease_expires_at, started_at, completed_at,
        result, error_code, error_message, graceful_requeues, paused, updated_at)
    ON battle_runs TO battlefield_engine;
GRANT SELECT ON battle_events, battle_replay_frames, battle_decisions TO battlefield_api;
GRANT SELECT, INSERT ON battle_events, battle_replay_frames TO battlefield_engine;
GRANT SELECT, INSERT, UPDATE ON battle_decisions TO battlefield_engine;

-- Both ask for agent tasks and may close one early. Only the gateway starts and answers them.
GRANT SELECT,
    INSERT (id, type, priority, owner_id, profile_id, runtime, model_identifier, reasoning_effort, model_label, prompt_version,
        input, run_group, run_limit, run_seconds, expires_at, finish_by, traceparent, tracestate),
    UPDATE (status, finished_at, error_category)
    ON agent_tasks TO battlefield_api, battlefield_engine;

-- UPDATE (id) lets the API lock the policy row while it admits a battle, and changes nothing.
GRANT SELECT ON runtime_policy TO battlefield_api, battlefield_engine;
GRANT UPDATE (id) ON runtime_policy TO battlefield_api;

-- +goose Down
-- The roles stay, because operators may have granted them to logins.
-- +goose StatementBegin
DO $$
BEGIN
    EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA %I FROM battlefield_api, battlefield_engine', current_schema());
    EXECUTE format('REVOKE USAGE ON SCHEMA %I FROM battlefield_api, battlefield_engine', current_schema());
END
$$;
-- +goose StatementEnd
