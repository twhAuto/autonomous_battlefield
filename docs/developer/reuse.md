# Reuse in another game

[Codebase index](codebase-guide.md) · [System architecture](../architecture/system-architecture.md)

This guide lists what a second game could take from this project, what belongs to the
battlefield, and in which order to separate them. The separation is a plan: no second game
exists, and both parts live in this repository until one does.

## What another game can use

| Part | Where | What ties it to the battlefield |
| --- | --- | --- |
| Work for models: stored tasks, their dispatch, the worker, the API tool loop, CLI runners, provider adapters, model profiles and access policy | [`platform/agents`](../../backend/internal/platform/agents) | The name `battlefield` in every CLI's tool settings, in span attributes and in the notification channel of new tasks |
| Sign-in, roles, invitations and display names | [`platform/identity`](../../backend/internal/platform/identity) | The names of the session cookie, the role-preview header, the roles setting and the Cloudflare group |
| Shared service code: routing, health, errors, logs, metrics, traces, the database pool and migration runner | The other folders of [`platform`](../../backend/internal/platform) | The metric prefix `battlefield` and the setting `BATTLEFIELD_ENVIRONMENT` |
| Rules for coding agents | [`wh-dev-tools`](https://github.com/twhAuto/wh-dev-tools#how-a-repository-uses-them) | Nothing |
| Skills and reviews for coding agents | [`wh-agent-skills`](https://github.com/twhAuto/wh-agent-skills#add-the-skills-to-a-project) | Nothing |
| Server, cluster, delivery and monitoring | [`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra) | See [add another application](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/add-application.md) |

The Go code of the platform imports nothing from the game, which
[`test/boundaries`](../../backend/test/boundaries/boundaries_test.go) checks. Two ties are in
the database, where no such check exists:

- The [migrations](../../backend/migrations) of the battlefield create the platform's tables:
  `agent_tasks`, `agent_execution_leases`, `model_access_policy`, `people` and the three
  `player_member*` tables. The platform's database tests run those migrations.
- The triggers of `agent_tasks` read the stop switch and the number of CLI slots from
  `runtime_policy`, which also holds the battle allowances. Battles read the switch there
  too, and leagues the number of slots.

## What belongs to the battlefield

| Part | Why it stays |
| --- | --- |
| [`internal/ai`](../../backend/internal/ai) with `agentview`, `briefing` and `decision` | They import `internal/game`: what a model sees, what it may answer and how an answer is checked are all written in units, factions and plans |
| `ai/prompts`, `ai/jobs`, `ai/mcpserver` and `internal/generation` | The texts, task types and tools for battle decisions and faction backgrounds |
| `ai/eval` and [`backend/evals`](../../backend/evals) | They score battle plans |
| `internal/battle`, `faction`, `league`, `analytics`, `game` and `telemetry` | The rules, their services and their log messages |
| The [frontend](frontend-guide.md) | No rule keeps a part of it free of battles and factions |

A second game writes its own version of these. [Add a task type](backend-guide.md#add-a-task-type)
shows how its work for models joins the platform.

## The order of the separation

Start when the second game does. Until then, a change that touches the platform and the
battlefield is one pull request, and a second repository would make it two.

1. Turn the names in the first table into settings, with today's names as the battlefield's
   values. Nothing that runs changes.
2. Move the stop switch and the CLI slots into a table of the platform, and give the
   platform's tables migrations of their own. Change the readers in the battle and league
   repositories with it, and the [rights](../architecture/database.md#component-roles) of the
   components. A new game's database then starts without battles.
3. Move `internal/platform` with its history into its own repository, as a Go module with
   versions, and let the battlefield use it. Its tests and one delivery must pass unchanged.
4. Build the second game on that module.

Do not build a shared interface for game rules. Two games are needed to see what they have in
common.
