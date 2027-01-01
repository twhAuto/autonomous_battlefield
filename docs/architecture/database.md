# Database

PostgreSQL is the system of record and the only coordination channel between the
API, the battle engine and the AI gateway. Processes never call each other to hand
over work: they claim rows, hold leases and record results in the database. This
page owns the schema, database access, coordination patterns and migration
conventions; the SQL in [`backend/migrations`](../../backend/migrations) is the
source of truth. [System architecture](system-architecture.md) describes the
runtime flows that use them; operations runbooks own backup, restore and migration
gates.

## Deployment and access

One PostgreSQL 17 instance runs as the `battlefield-postgres` StatefulSet. K3s
places its volume on the retained `battlefield-retained` storage class.

Each process signs in with a login of its own. An application `.env` holds one address
for each, and a pod receives only its own, as `DATABASE_URL`:

| Process | Address in `.env` | Rights |
| --- | --- | --- |
| Migration job (`cmd/server -migrate`) | `DATABASE_URL` | Owns the schema; needs `CREATEROLE` for the roles and logins it creates |
| API (`cmd/server`) | `API_DATABASE_URL` | `battlefield_api` |
| Engine (`cmd/engine`) | `ENGINE_DATABASE_URL` | `battlefield_engine` |
| AI gateway (`cmd/aigateway`) | `AI_GATEWAY_DATABASE_URL` | `battlefield_ai_gateway` |
| Agent (`cmd/agent`) | None | None: it reaches data only through the AI gateway |

The migration job also receives the three component addresses. After the migrations, it
creates each login or sets its password, and grants it its component's role. To change a
password, change the address and deploy; the running pods cannot open new connections
until the deployment restarts them. The job sends PostgreSQL a SCRAM-SHA-256 hash and
never the password. It refuses a name that belongs to anything else, such as the owner,
an operator or another component, and leaves that login as it is. A login whose name is
not in use any more stays until an operator drops it.

The API, the engine and the AI gateway limit every connection they open: PostgreSQL
cancels a statement after `database.statementTimeout` and ends a connection whose
transaction waits for its next statement longer than `database.idleInTransactionTimeout`
([defaults](system-architecture.md#9-configuration-and-profile-availability)). Waiting for
a lock is part of a statement, so there is no separate lock limit. The services send the
limits when they connect; the server, the database and the logins have none. The migration
job, the backup before it and an operator's `psql` therefore run without limits.

Deployment stops before it changes anything when a component has no login of its own.
[`add-database-logins.cjs`](../../scripts/dev/add-database-logins.cjs) adds the missing
addresses to an `.env` file, with random passwords, and prints only their names. It keeps
every address that already has a login of its own:

```bash
./scripts/dev/add-database-logins.cjs path/to/.env
```

### Component roles

Each table belongs to one component, and only that component changes it. Two tables
are shared, because they are where work passes from one component to another.

| Table | Changed by | Also read by |
| --- | --- | --- |
| `factions`, `leagues`, `league_entrants`, `league_fixtures`, `people`, `player_members`, `player_membership_sync`, `player_membership_audit`, `model_access_policy`, `faction_generation_accounts`, `faction_background_generations` | API | AI gateway, `faction_background_generations` only |
| `battle_events`, `battle_replay_frames`, `battle_decisions` | Engine | API; AI gateway, `battle_decisions` only |
| `battle_runs` | API and engine. The API creates a battle, pauses it and stops it; the engine claims it and writes its course and result | |
| `agent_tasks` | API, engine and AI gateway. The API and the engine create a task and can close it early; the AI gateway starts it and records its answer, usage and failure | |
| `agent_execution_leases` | AI gateway | |
| `runtime_policy` | No component; an operator sets it with the owner's login | API, engine, AI gateway |

Three `NOLOGIN` roles, `battlefield_api`, `battlefield_engine` and
`battlefield_ai_gateway`, hold the rights for this. A role reads whole tables, and on the
shared tables it writes only the columns that its component writes: the API cannot
store a battle's result, and only the AI gateway can store an answer. Rights do not limit
the values in those columns: when a component may change the status of a battle or a task
is a rule of its code. A few rights are narrower or wider than the table says:

- The API can add to `player_membership_audit` but neither read nor change it.
- The API and the AI gateway may update `runtime_policy.id`, which PostgreSQL requires
  before they can lock the row. They cannot change a limit or the stop switch.
- `battle_controller_evaluation` is readable by the AI gateway. No component reads
  `friend_ai_usage`.

No role can change the schema, delete a battle or act as another role. The migrations
name only roles, never a login or a password.

`migrations/component_roles_integration_test.go` compares the rights of every role on
every table with a list. The repository and API integration tests run a component's
code on connections that hold only its role's rights (`postgrestest.As`), so a query
that needs another right fails there and not in a running process.

## Schema

| Table or view | Purpose | Key rules |
| --- | --- | --- |
| `factions` | Reusable faction identity: name, doctrine, background, emblem, owner | `emblem` is one of 12 identifiers (check constraint, default `star`) and is not part of battle snapshots. `ruleset_id` and `blueprint` are legacy-only. Battles snapshot faction data, so deleting a faction never changes a battle |
| `battle_runs` | One battle: scenario snapshot and its rules version, initial and current state, status, lease, attempt and graceful-requeue count, pause flag, result, owner, admission exemption, Tester allowance, decision-budget exemption, trace context | Status `queued`, `running`, `completed`, `failed` or `stopped`. A lease owner and expiry are both set or both null, and only while `running` |
| `battle_events` | Ordered events per battle attempt | Primary key `(battle_id, attempt, sequence)` makes inserts idempotent and serves event paging |
| `battle_replay_frames` | One engine checkpoint per decision window of a battle attempt (tick 0, then every `decisionIntervalTicks`), with that tick's events | Written in the same lease-guarded statement as the tick. Primary key `(battle_id, attempt, tick)` makes inserts idempotent and finds the nearest earlier checkpoint. `checkpoint` is a JSON object about the size of one `current_state`; `events` is a JSON array. Frames of every attempt stay until the battle is deleted |
| `battle_decisions` | One strategy decision window: frozen observation and hash, controller, profile, model and `reasoning_effort` (empty for the model default), resolved plan, fallback source, trace context | Unique per `(battle_id, attempt, faction_id, target_tick)`. Status `pending` until the engine settles the decision as `accepted` or `fallback`; exactly the settled ones have a `resolved_plan`. A model's run and answer are on the `agent_tasks` row with the same ID, which scripted and reused plans do not have. `faction_id` is snapshot data, not a foreign key |
| `leagues` | One AI league: owner, name, status, request digest, secret battle-ID salt, maps, battle timing, group count, champion | Status `running`, `completed` or `cancelled`; `completed_at` is set exactly when it is not running, and a champion only when completed |
| `league_entrants` | One competitor per league: entry index, group, faction ID, faction name copied at creation, requested controller, and once disqualified the time, Admin and reason | Primary key `(league_id, entrant_index)`; one entrant per faction per league. No foreign key to `factions`, so deleting a faction never breaks a league. `disqualified_at` and `disqualified_by` are set together; a reason of up to 200 characters only with them |
| `league_fixtures` | One match, played as one battle: play sequence, stage, group, round, tie, home and away entrants, map, status, attempts, current battle | IDs are derived from the league and the match's stage, group, round and tie, so repeated writes are no-ops. Group fixtures are rounds 1–3 with ties 1–2; knockout fixtures are round 1. Status `pending`, `running`, `completed`, `void`, `cancelled` or `forfeited`; a running fixture has a battle, and exactly the forfeited ones name the disqualified side in `forfeit` (`home`, `away` or `both`). `battle_id` is unique and set to null if that battle is deleted. Results are read from the battle, not copied |
| `faction_generation_accounts` | Per-actor row used as a generation lock | Locked `FOR UPDATE` while creating a request |
| `faction_background_generations` | Requests for a faction background, with the draft they started from | Unique `(actor_id, idempotency_key)`. The run and its result are on the `agent_tasks` row with the same ID, written in the same transaction |
| `agent_tasks` | Work for a model, such as a battle decision or a faction background: type, priority, owner, profile and frozen model, input, run limit, deadlines, worker, answer, error category, usage, metadata, times of the run, trace context | Shares its ID with its creator's own row, without a foreign key. Status `queued`, `running`, `succeeded` or `failed`; exactly the succeeded tasks have an `answer`. `run_limit` caps how many tasks of one `run_group` may run, and both are set or neither |
| `runtime_policy` | Singleton: AI stop switch, battle allowances, per-battle model budget, CLI concurrency | Row lock serializes every admission decision |
| `agent_execution_leases` | Active CLI execution slots, keyed by task ID | Rows expire shortly after their task and are pruned when a task starts |
| `model_access_policy` | Singleton administrator model-access policy | `version` rejects conflicting saves |
| `player_members` / `player_membership_sync` / `player_membership_audit` | Managed Player and Tester grants with each member's role, Cloudflare Access group synchronization state, and audit history | Unique email; versioned desired and synced state. `role` is `player` or `tester`; a role change keeps the version. Audit actions are `grant`, `remove`, `retry`, `import` and `role`, with the role set by a grant, import or role change. Removed members [expire](#expiry); deleting one sets its audit rows' `member_id` to null and keeps them |
| `people` | One row per Admin, Tester or Player who has read their session or set a name: role as last recorded, optional display name | Written by the API; Guests and service identities are never stored. `role` is `admin`, `tester` or `player`. `display_name` is null or 3–24 letters, digits, spaces, hyphens or underscores with no leading or trailing space (check constraint), unique ignoring case. Owner IDs in other tables are not foreign keys to it: an owner without a row is labelled as unnamed |
| `battle_controller_evaluation` (view) | Per-controller decision count, fallback and invalid-plan rates, latency, tokens, plan diversity and win rate | Readable by the AI gateway role. `GET /v1/analytics` reports these figures by model and reasoning effort as well, from `battle_runs`, `battle_decisions` and `agent_tasks` |
| `friend_ai_usage` (view) | Model usage per identity across all tasks | Private reporting view |
| `goose_db_version` | Goose's applied-migration ledger | Production recovery records compare it before approving an image rollback |

These diagrams show every column of every table, generated from the schema after
migration `00033` with keys marked `PK` and `FK`. Update them with any schema
change. Battles snapshot faction data instead of referencing `factions`, so
deleting a faction never changes a battle. Gameplay content lives in the frozen
scenario and state JSON of `battle_runs`, not in relational columns: each battle
keeps the ruleset and map it started with, workers never re-resolve catalog IDs,
and retired IDs stay readable in saved battles. Gameplay changes therefore need no
schema migration. The one relational copy, `rules_version`, is a stored column
generated from the snapshot's `rulesVersion`, so battle history filters by version
and lists the versions in use through an index.

### Battles

```mermaid
erDiagram
    BATTLE_RUNS ||--o{ BATTLE_EVENTS : "records (cascade)"
    BATTLE_RUNS ||--o{ BATTLE_REPLAY_FRAMES : "checkpoints (cascade)"
    BATTLE_RUNS ||--o{ BATTLE_DECISIONS : "coordinates (cascade)"
    BATTLE_RUNS {
        uuid id PK
        text scenario_id
        text scenario_digest
        jsonb scenario_snapshot
        bigint requested_ticks
        bigint current_tick
        text status
        int attempt
        text lease_owner
        timestamptz lease_expires_at
        jsonb result
        text error_code
        text error_message
        timestamptz created_at
        timestamptz started_at
        timestamptz completed_at
        timestamptz updated_at
        jsonb initial_state
        jsonb current_state
        bool paused
        text traceparent
        text tracestate
        text owner_id
        bool admission_exempt
        int graceful_requeues
        bool decision_budget_exempt
        bool tester_allowance
        text rules_version
    }
    BATTLE_EVENTS {
        uuid battle_id PK,FK
        int attempt PK
        bigint sequence PK
        bigint tick
        text type
        jsonb payload
        timestamptz created_at
    }
    BATTLE_REPLAY_FRAMES {
        uuid battle_id PK,FK
        int attempt PK
        bigint tick PK
        jsonb checkpoint
        jsonb events
        timestamptz created_at
    }
    BATTLE_DECISIONS {
        uuid id PK
        uuid battle_id FK
        int attempt
        uuid faction_id
        bigint target_tick
        bigint version
        text status
        text controller_type
        text profile_id
        text provider
        text runtime
        text model_identifier
        text prompt_version
        text tool_schema_version
        jsonb observation
        text observation_hash
        jsonb resolved_plan
        text fallback_source
        timestamptz created_at
        timestamptz resolved_at
        text traceparent
        text tracestate
        text reasoning_effort
    }
```

### Leagues

```mermaid
erDiagram
    LEAGUES ||--o{ LEAGUE_ENTRANTS : "enters (cascade)"
    LEAGUES ||--o{ LEAGUE_FIXTURES : "schedules (cascade)"
    LEAGUE_ENTRANTS ||--o{ LEAGUE_FIXTURES : "plays home or away"
    BATTLE_RUNS |o--o| LEAGUE_FIXTURES : "plays (set null)"
    LEAGUES {
        uuid id PK
        text owner_id
        text name
        text status
        text request_digest
        text battle_salt
        text_array scenario_ids
        int requested_ticks
        text tick_duration
        int decision_interval_ticks
        int group_count
        int champion_entrant
        timestamptz created_at
        timestamptz updated_at
        timestamptz completed_at
    }
    LEAGUE_ENTRANTS {
        uuid league_id PK,FK
        int entrant_index PK
        int group_index
        uuid faction_id
        text faction_name
        jsonb controller
        timestamptz disqualified_at
        text disqualified_by
        text disqualification_reason
    }
    LEAGUE_FIXTURES {
        uuid id PK
        uuid league_id FK
        int sequence
        text stage
        int group_index
        int round
        int tie
        int home_entrant FK
        int away_entrant FK
        text scenario_id
        text status
        int attempts
        uuid battle_id FK
        text forfeit
        timestamptz updated_at
    }
```

### Factions, generation and AI policy

```mermaid
erDiagram
    FACTION_GENERATION_ACCOUNTS ||--o{ FACTION_BACKGROUND_GENERATIONS : "owns"
    FACTIONS {
        uuid id PK
        text name
        timestamptz created_at
        text ruleset_id
        jsonb blueprint
        text doctrine
        text background
        text owner_id
        text emblem
    }
    FACTION_GENERATION_ACCOUNTS {
        text actor_id PK
        timestamptz last_admitted_at
    }
    FACTION_BACKGROUND_GENERATIONS {
        uuid id PK
        text actor_id FK
        text idempotency_key
        text input_hash
        jsonb input
        timestamptz created_at
    }
    AGENT_TASKS {
        uuid id PK
        text type
        int priority
        text owner_id
        text status
        text profile_id
        text runtime
        text model_identifier
        text reasoning_effort
        text model_label
        text prompt_version
        jsonb input
        text run_group
        int run_limit
        int run_seconds
        timestamptz finish_by
        timestamptz expires_at
        text worker_id
        jsonb answer
        int invalid_answers
        text error_category
        jsonb usage
        jsonb metadata
        text traceparent
        text tracestate
        timestamptz created_at
        timestamptz claimed_at
        timestamptz finished_at
        timestamptz context_served_at
        timestamptz reported_at
    }
    RUNTIME_POLICY {
        bool id PK
        bool ai_enabled
        int player_daily_battles
        int player_unfinished
        int global_unfinished
        int decision_executions
        int cli_concurrency
        int tester_daily_battles
        int tester_unfinished
    }
    AGENT_EXECUTION_LEASES {
        uuid id PK
        timestamptz expires_at
    }
    MODEL_ACCESS_POLICY {
        bool id PK
        bigint version
        jsonb policy
        text updated_by
        timestamptz updated_at
    }
```

### People and Player membership

```mermaid
erDiagram
    PLAYER_MEMBERS |o--o{ PLAYER_MEMBERSHIP_AUDIT : "audited by"
    PEOPLE {
        text actor_id PK
        text display_name
        text role
        timestamptz updated_at
    }
    PLAYER_MEMBERS {
        uuid id PK
        text email
        bool desired_access
        bigint version
        bigint synced_version
        timestamptz updated_at
        text role
    }
    PLAYER_MEMBERSHIP_AUDIT {
        bigint id PK
        uuid member_id FK
        text actor_id
        text action
        timestamptz created_at
        text role
    }
    PLAYER_MEMBERSHIP_SYNC {
        bool id PK
        bool initialized
        bigint version
        bigint synced_version
        int attempts
        timestamptz next_attempt
        text last_error
    }
```

`runtime_policy`, `model_access_policy` and `player_membership_sync` are
single-row tables (`id boolean PRIMARY KEY CHECK (id)`).

### Indexes

Every table also has its primary-key index (`PK` above). The other indexes, from the
same migrated schema, are:

| Table | Index | Columns and condition | Serves |
| --- | --- | --- | --- |
| `battle_runs` | `battle_runs_unpaused_claim_idx` | `(status, lease_expires_at, created_at, id)` where `status` is `queued` or `running` and not `paused` | Engine battle claims |
| `battle_runs` | `battle_runs_claim_idx` | Same columns where `status` is `queued` or `running`, paused or not | No current query; claims use `battle_runs_unpaused_claim_idx` |
| `battle_runs` | `battle_runs_history_idx` | `(created_at DESC, id DESC)` | Battle history pages, newest first |
| `battle_runs` | `battle_runs_rules_version_history_idx` | `(rules_version, created_at DESC, id DESC)` | Battle history pages of one rules version, and the list of recorded versions |
| `battle_runs` | `battle_runs_owner_created` | `(owner_id, created_at)` | Per-owner admission counts |
| `battle_events` | primary key | `(battle_id, attempt, sequence)` | Idempotent inserts and event paging |
| `battle_replay_frames` | primary key | `(battle_id, attempt, tick)` | Idempotent inserts and the latest checkpoint at or before a replay tick |
| `battle_decisions` | `battle_decisions_battle_id_attempt_faction_id_target_tick_key` | Unique `(battle_id, attempt, faction_id, target_tick)` | One decision per faction per window |
| `battle_decisions` | `battle_decisions_window_idx` | `(battle_id, attempt, target_tick, faction_id)` | Decision-window lookups |
| `faction_background_generations` | `faction_background_generations_actor_id_idempotency_key_key` | Unique `(actor_id, idempotency_key)` | Idempotent request creation |
| `faction_background_generations` | `faction_generation_quota` | `(actor_id, created_at)` | Daily allowance counts |
| `agent_tasks` | `agent_tasks_queue_idx` | `(priority DESC, created_at, id)` where `status = 'queued'` | Task claims |
| `agent_tasks` | `agent_tasks_open_idx` | `(expires_at)` where `status` is `queued` or `running` | Closing overdue tasks, and finding an owner's open task |
| `agent_tasks` | `agent_tasks_run_group_idx` | `(run_group)` where it is set and `claimed_at` is not null | Counting a group's runs |
| `agent_execution_leases` | `agent_execution_expiry` | `(expires_at)` | Pruning and counting active CLI leases |
| `player_members` | `player_members_email_key` | Unique `(email)` | One membership per email |
| `people` | `people_display_name_key` | Unique `(lower(display_name))`; nulls never conflict | Display names unique ignoring case |

## Coordination patterns

### Claims and leases

Workers claim queued rows with `FOR UPDATE SKIP LOCKED`, so concurrent workers never
block on or double-claim the same row.

- **Battles:** the engine claims unpaused `queued` battles, or `running` battles
  whose lease expired, while `attempt - graceful_requeues` is below
  `engine.maxAttempts`, through the partial index `battle_runs_unpaused_claim_idx`.
  Each claim increments `attempt` and restarts from `initial_state`, so every
  attempt keeps its own events, decisions and replay frames. A
  [requeue](system-architecture.md#battle-retries) increments
  `graceful_requeues` (migration `00019`), refunding the attempt it interrupted,
  and closes that attempt's open decision tasks with `battle_stopped`; only crashed or
  lease-expired attempts spend the budget. Tick writes extend the
  lease only where status, attempt and lease owner still match, so a previous owner
  cannot write, requeue or fail the battle after a reclaim.
- **Agent tasks:** the AI gateway claims the queued task with the highest priority, then
  the oldest, among the worker's types and profile IDs. It sets `status='running'`, the
  worker ID and an expiry `run_seconds` later, or at `finish_by` if that is sooner. A task
  runs once: a run that ends without a report leaves its task to [expire](#expiry).
  [Model execution](ai-decisions.md#model-execution) gives the times of a decision's task.
- **League scheduling:** each pass takes transaction advisory lock `741928320` with
  `pg_try_advisory_xact_lock` and skips when another API replica holds it.
  Cancellation takes the blocking form, so it cannot race a battle start. It waits no
  longer than the statement limit and then fails, and the Admin can cancel again.

### Admission triggers

PL/pgSQL triggers enforce limits inside the same transaction as the write, so every
API replica, engine and AI gateway instance sees one serialized policy:

| Trigger (function) | Fires | Effect |
| --- | --- | --- |
| `friend_battle_admission` (`admit_friend_battle`) | Before inserting a battle | Locks `runtime_policy` and rejects with SQLSTATE `P0429` when the owner reached the daily or unfinished allowance, or the global unfinished cap. The `tester_*` allowances apply when the battle sets `tester_allowance`, which the API does only for a Tester; other battles use the `player_*` ones. Skips `legacy-admin` and `admission_exempt` (Admin) battles; retried IDs reach the unique constraint without spending an allowance |
| `agent_task_admission` (`admit_agent_task`) | Before inserting a task | A new task becomes `failed` with `ai_disabled_or_budget` when AI is stopped or its group has used up its runs, so its creator can react at once: the engine falls back, and a background request is rolled back and refused |
| `agent_task_start` (`start_agent_task`) | Before a claim sets `status` to `running` | Locks `runtime_policy`. Cancels the claim (returns `NULL`) when AI is stopped or CLI slots are full, prunes expired leases, marks the task `failed` with `run_limit` when its group has used up its runs, and inserts a CLI lease |
| `agent_task_end` (`release_agent_execution`) | After a worker reports usage | Deletes the task's CLI lease |

Defaults (`runtime_policy`): the Player and Tester battle allowances and the global
cap listed in [admission limits](api.md#admission-limits), 100 model runs per
battle, 4 CLI slots (1–8). The decision tasks of a battle form one `run_group`, whose
`run_limit` is that number. API runs do not take CLI slots. Paused battles remain `queued` or `running`, so they
still count as unfinished. Admin battles skip the allowances but count toward other
identities' global cap. League battles are Admin battles whose tasks have no run limit:
only the league scheduler sets `decision_budget_exempt`, and only for an Admin owner.

Rows created before ownership existed belong to `legacy-admin`, which bypasses the
battle allowances for migrations and trusted fixtures; application identities,
including the local Admin, cannot select that owner ID.

Background generation is admitted in application code under the actor's
`faction_generation_accounts` row lock: `ai.backgroundGeneration.dailyAllowance`
(default 10) requests per UTC day, counting queued ones that later expire, with one
open task per actor and same-key retries returning the first request.

A Player's faction create is also admitted in application code. One transaction
takes advisory lock `pg_advisory_xact_lock(741928330, hashtext(owner_id))`, checks
that the owner owns no faction, and inserts, so concurrent creates by one owner
run one after another and the later one sees the earlier faction. An `id` already
in use skips the check and reaches the unique constraint, as a retry does. Tester
and Admin creates take no lock. The [faction rules](api.md#factions) state the
limit.

### Lock order

Transactions that meet on more than one lock take the locks in one order. Otherwise two of
them could each wait for the other, and PostgreSQL would end one with a deadlock (`40P01`).

- **Membership:** the `player_membership_sync` row, then `player_members` rows.
- **Leagues:** the scheduler's advisory lock, then rows. A pass locks fixtures before their
  league and a cancellation does the reverse, so only the advisory lock keeps them apart.
- **Battles:** the battle, its tasks, `runtime_policy`, then the CLI leases. A claim starts at
  the task, so its trigger must not lock the battle. Creating a battle locks `runtime_policy`
  first, but no other transaction can lock a row that is not committed.
- **Backgrounds:** the actor's `faction_generation_accounts` row, then tasks.

A transaction that ends with a deadlock is not repeated in place; the error is handled like
any other database error. Only the membership sync reads with repeatable read and can
therefore fail because another transaction changed its rows (`40001`). It makes one attempt.
The database then discards the confirmation or the backoff, but Cloudflare keeps a list that
it has accepted. The reconciler's next pass replaces that list with the current members.

### Wake-up notifications

Inserting a task runs `pg_notify('battlefield_agent_task_ready', …)`.
The AI gateway listens on that channel to wake long-polling claims. The notification carries no
authoritative data and is safe to miss: every woken worker still claims through the
locked query, and workers claim again after each long poll ends. The engine is not notified
when a plan arrives: it counts the window's open tasks until none is left or its wait ends.

### Idempotency and versions

- Battle events are keyed by `(battle_id, attempt, sequence)`.
- Replay frames are keyed by `(battle_id, attempt, tick)`; a retried tick write keeps
  the first frame.
- A task takes one answer, and only while it is `running` and within its time. A decision's
  answer is the plan with the submission's idempotency key: the same key again returns the
  accepted result, and any other later submission gets a conflict. A background accepts
  only the same text again.
- To settle a decision, the engine closes its task if it is still open and stores the task's
  plan, or the fallback, in one transaction. The row lock on the task lets either the answer
  or the fallback win, so the plan that is played is always the stored one. Settling
  increments the decision's `version`, which a submission must name together with its
  `target_tick`.
- A decision's task is created under a share lock on its battle, and only while the attempt
  is running, so stopping, expiring or requeueing a battle either closes the task or prevents
  it. The tasks of an attempt whose engine crashed stay open until they expire.
- Background requests are unique per `(actor_id, idempotency_key)`.
- Battle creation retries with the same ID reach the primary-key constraint without
  counting against admission.
- League fixture IDs derive from the league and the match's stage, group, round and
  tie, not its play order: groups advance independently, so a match opened again after
  a rolled-back pass may get another sequence but keeps its ID. League battle IDs derive
  from the fixture, the attempt and `leagues.battle_salt`, a secret the API never
  returns, so an interrupted scheduling pass finds the battle it created and nobody
  else can take that ID first. A pass adopts an existing battle only when its owner,
  budget exemption, map and factions match the fixture; otherwise the attempt is
  spent.

### Expiry

- **Battles:** the engine sweeps at startup and every minute. Battles older than one
  hour, including queued and paused time, become `failed` with `battle_timeout`,
  and their open decision tasks become `failed` with `battle_stopped`.
- **Agent tasks:** closed lazily whenever a task is read or claimed. One past its expiry
  becomes `failed`, with `queue_timeout` if it was queued and `timeout` if it was running.
- **CLI leases:** pruned whenever a task starts and deleted when usage is reported.
- **Removed members:** each API replica's membership reconciler purges when it
  starts and then hourly. It deletes a member, and with it the email, once the member
  was removed more than seven days ago and Cloudflare has confirmed the removal; a
  removal still awaiting confirmation is kept. The purge takes the singleton
  desired-state lock that membership changes take, so a concurrent grant either
  restores the member first or creates a new member afterwards.

## Migrations

Migrations are SQL files in [`backend/migrations`](../../backend/migrations),
embedded into the backend binary (`migrations.Files`) and applied with Goose by
`cmd/server -migrate`. Deployment runs this as the `battlefield-migrate` Job before
rolling out application workloads. `internal/platform/postgres.NewMigrationProvider` holds a
database-wide advisory session lock, so concurrent runs and parallel tests cannot
interleave DDL.

- Add a new numbered migration for every schema change; never change the SQL of one
  that may have been applied to a shared database. Comment-only edits are safe: Goose
  does not checksum files and comments never execute.
- Start each file with a comment describing the change, and include one
  `-- +goose Up` and one `-- +goose Down` section; wrap every dollar-quoted DO block
  and function body in `StatementBegin`/`StatementEnd`. `migrations/embed_test.go`
  enforces these rules and contiguous version numbers.
- Guard data-dependent downgrades instead of silently discarding rows.
  `migrations/round_trip_integration_test.go` applies migrations one at a time,
  recording the schema after each (columns with type, nullability and default,
  indexes, views, constraints, functions and triggers), then runs each Down and
  requires exactly the previous version's schema. 00017's Down renames the
  cluster-wide role, so the earlier migrations are taken down only from 00016.
- Grant a new table to its [component's role](#component-roles) in the migration that adds
  it, and add it to `componentRights` in `migrations/component_roles_integration_test.go`,
  which fails for a table it does not know. Nothing is granted by default.
- Grant a new column of `battle_runs` or `agent_tasks` to the component that writes it.
  Every role that reads a table can read its new columns without a grant, so data that
  another component must not see belongs in a table of its own.
- Update repository scanning, serialization and tests in the same change, and update
  this page when tables, roles, triggers or coordination rules change.

When a column rename must span workload releases, use **expand, migrate, contract**.
The schema above uses `runtime_policy.player_daily_battles`. This worked example
starts with a test copy of the singleton policy table where the column is named
`daily_battles`.

1. **Expand.** Add `player_daily_battles` as a nullable integer. Keep readers on
   `daily_battles`. Update every writer, including policy maintenance SQL, to set
   both columns to the same value in one statement. An older writer can still
   update only `daily_battles` during rollout.
2. **Backfill and verify.** Once every writer sets both columns, copy the
   operator's value. The update is safe to repeat. The count must be zero
   after the backfill and after a policy update.

   ```sql
   UPDATE runtime_policy SET player_daily_battles = daily_battles
   WHERE player_daily_battles IS DISTINCT FROM daily_battles;

   SELECT count(*) FROM runtime_policy
   WHERE player_daily_battles IS DISTINCT FROM daily_battles;
   ```

3. **Switch reads, then writes.** Once all supported writers, including rollback
   versions, maintain both columns, repeat the backfill and zero-count check
   to catch any intervening single-column writes. Apply the required default,
   positive-value check and `NOT NULL` constraint to `player_daily_battles`. Switch the
   allowance query and the `admit_friend_battle` trigger to read it. Verify that
   both report or enforce the configured limit while writers still maintain both
   columns. Once every supported reader uses the new name, retire writes to
   `daily_battles` in a workload release.
4. **Contract.** Drop `daily_battles` in a later numbered migration, once all
   running workloads and supported rollback targets can operate without it.
   A workload that still mentions the column would fail as soon as the migration
   Job runs, before its replacement starts.

The [backend guide](../developer/backend-guide.md#database-migrations-and-adapters)
covers adapter structure and migration tests. Production migrations save and
validate a database backup first. [Jenkins production delivery](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#production-delivery)
owns the migration gate, the [local walkthrough](../developer/local-kubernetes.md#migration-gate)
shows how to inspect it, and [K3s delivery](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/k3s-delivery.md) covers
backup, restore and recovery records.
