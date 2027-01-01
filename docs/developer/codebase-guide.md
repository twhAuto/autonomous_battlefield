# OrdinalFrontier Codebase Guide

Use this guide to find where code lives and where to start a change. For runtime
boundaries, data flows, durability and security, see the
[system architecture](../architecture/system-architecture.md). The focused guides
own the detail:

- [Local setup](local-setup.md) and [continuous integration](ci.md): development environment and verification.
- [Backend guide](backend-guide.md): package ownership, persistence, configuration, AI execution, and a [feature map](backend-guide.md#feature-map) of where each cross-cutting feature's code and tests live.
- [Frontend guide](frontend-guide.md): feature ownership, shared contracts and styles.
- [Tooling guide](tooling-guide.md): scripts, test layout and CI implementation.
- [Releases](releases.md): image versions, image reuse, the release file and changes to battle rules.
- [Reuse in another game](reuse.md): what a second game could take, and what belongs to this one.

On this page: [repository map](#repository-map) · [layers](#layers) · [executables](#executable-entry-points) ·
[change paths](#common-change-paths) ·
[reading order](#suggested-reading-order) · [contribution workflow](#contribution-workflow)

## Repository map

```text
autonomous_battlefield/
├── .agents/shared-skills/      # Submodule with the skills that all OrdinalFrontier repositories share
├── .agents/skills/             # This repository's skills, and links to the shared ones
├── .claude/skills/             # Links to all of these skills for Claude Code
├── .github/pull_request_template.md # PR sections, including the required AI-assistance record
├── backend/
│   ├── cmd/{server,engine,aigateway,agent,aieval}/ # Startup and command wiring
│   │   └── internal/startup/   # Flags, tracing, listener and pool wiring shared by cmd/*
│   ├── internal/
│   │   ├── battle/{api,service,catalog,worker,repo,resultcache,metrics}/
│   │   ├── faction/{api,service,repo}/
│   │   ├── league/{api,service,repo}/ # AI leagues; the league package holds the pure rules
│   │   ├── analytics/{api,service,repo}/ # Completed-battle summaries; the analytics package aggregates
│   │   ├── game/               # Deterministic state transitions
│   │   │   └── controller/     # Infrastructure-free controller contracts
│   │   ├── platform/           # Code any game could use
│   │   │   ├── agents/         # Tasks, their dispatch, the worker, runners, providers and tokens;
│   │   │   │                   # model profiles and who may use them
│   │   │   ├── identity/{authn,members,people}/ # Sign-in and permissions, invitations, display names
│   │   │   ├── observability/  # logging, metrics, tracing, requestid, redact (leaf packages)
│   │   │   ├── httpapi/        # Routing, strict JSON, access logs, health and readiness
│   │   │   ├── apierror/       # Stable JSON error envelope and codes for /v1
│   │   │   ├── postgres/       # Connection pool, migration runner, notifications
│   │   │   ├── pagination/     # Cursors for lists ordered by creation time and ID
│   │   │   └── signedtoken/    # HMAC signing for capability tokens and local session cookies
│   │   ├── ai/                 # Shared decision contracts; subpackages for validation, model
│   │   │                       # views, prompts, jobs, the AI gateway's tools and evaluations
│   │   ├── generation/         # Faction background requests and quotas
│   │   ├── telemetry/          # The game's log messages and the traces it always keeps
│   │   └── ...                 # app, config
│   ├── test/                   # Cross-package tests and fixtures; no runtime code
│   │   ├── apicontract/        # openapi.yaml stays in step with served routes, error codes and bodies
│   │   ├── boundaries/         # Forbidden dependencies and the generated component map
│   │   ├── conventions/        # Source checks, such as span errors going through tracing.RecordError
│   │   ├── integration/        # End-to-end API and engine run against PostgreSQL
│   │   └── performance/        # k6 scenarios and query-plan SQL fixtures
│   ├── migrations/             # Embedded SQL migrations and their PostgreSQL tests
│   ├── gamedata/               # Game content embedded in the server: content libraries,
│   │                           # rulesets and scenarios, plus their bundle digest
│   └── evals/                  # Evaluation cases and pricing configuration
├── frontend/src/
│   ├── app/                    # Application shell, routes, integration tests
│   ├── features/{battles,factions,leagues,analytics,auth,admin}/ # Feature pages, API clients, unit tests
│   ├── shared/{api,domain,components,hooks,styles}/ # Shared contracts, visuals, and foundations
│   ├── pages/                  # General pages, including Home
│   └── test/                   # Shared test setup
├── infra/
│   ├── deploy/                # The game's Kubernetes files, their local overlays and policy, and
│   │                          # the settings and supported CLI versions of the CLI worker
│   ├── jenkins/               # The on-demand assurance pipeline
│   └── local/                 # Cluster services for Kind; standalone PostgreSQL, optional Redis and DBHub
├── scripts/
│   ├── dev/                    # Dev cluster, local deployment, host agents and failure drills
│   ├── test/                   # Test runners, deployment and runtime assurance script tests
│   ├── ci/                     # Lint, builds, coverage summaries, image assurance
│   ├── perf/                   # k6 launcher and PostgreSQL query-plan measurement
│   ├── security/               # Security-test launcher
│   ├── review/                 # Codex/Claude cross-review runner
│   └── lib/                    # Shared script functions
└── docs/{game,developer,architecture}/
```

## Layers

The system has four layers. A layer says what something is for, not which folder it is in.

| Layer | What it holds | Where |
| --- | --- | --- |
| Infra | Where things run: servers, cluster, delivery, Jenkins, monitoring, backups | [`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra) |
| Platform | Shared services any game could use: identity, agent orchestration, shared service code | [`backend/internal/platform`](../../backend/internal/platform) |
| Game | The battlefield itself, with its images, Kubernetes files and settings | The rest of this repository |
| Dev tools | How it is built and checked: local environment, tests, AI evaluation, review tools | See the [tooling guide](tooling-guide.md#dev-tools); the parts that every repository shares come from [`wh-dev-tools`](https://github.com/twhAuto/wh-dev-tools) |

The game may use the platform, but the platform must not use the game, which
[`test/boundaries`](../../backend/test/boundaries/boundaries_test.go) checks. The game says
what runs and what it needs; infra decides where and how. Nothing here needs a checkout of
`ordinalfrontier-infra` to build, test or run the game locally. What a second game could take
from these layers is in [reuse in another game](reuse.md).

Infra reads these files from the release it deploys, so moving or renaming one breaks
delivery until infra follows:

- the folders `application*` and `migration` in `infra/deploy/base`, and `infra/deploy/overlays/local`;
- the supported CLI versions and managed settings in `infra/deploy/agent-vm`;
- the [settings list](../../backend/settings/environment.json) and its
  [rules](../../scripts/lib/application-rules.cjs);
- the load scenario `backend/test/performance/k6-smoke.js`;
- the constant `ProtocolVersion` in
  [`contract.go`](../../backend/internal/platform/agents/contract.go), to warn before a release
  that the CLI worker must be updated.

## Executable entry points

The backend has six commands in one Go module: four runtime processes and two offline commands, for AI evaluation and deployed settings. The application image contains the four runtime binaries.

| Process | Entry point | What the entry point owns |
| --- | --- | --- |
| API | [`backend/cmd/server/main.go`](../../backend/cmd/server/main.go) | Flags, configuration, migrations and the components' database logins, PostgreSQL startup, catalog loading, application wiring, HTTP lifecycle |
| Engine | [`backend/cmd/engine/main.go`](../../backend/cmd/engine/main.go) | Configuration, PostgreSQL startup, worker construction, health server, signals, graceful requeue/shutdown |
| AI gateway | [`backend/cmd/aigateway/main.go`](../../backend/cmd/aigateway/main.go) | Restricted repository construction, PostgreSQL notification listener, MCP tool and agent dispatch routes, HTTP lifecycle |
| Agent | [`backend/cmd/agent/main.go`](../../backend/cmd/agent/main.go) | Profile registry, decision worker, health and drain-status endpoints, `-check-config`, drain/resume on `SIGUSR1`/`SIGUSR2` ([`drain_unix.go`](../../backend/cmd/agent/drain_unix.go)), and a shutdown that waits up to 20 seconds for in-flight jobs to report |
| AI evaluation | [`backend/cmd/aieval/main.go`](../../backend/cmd/aieval/main.go) | Evaluation case execution, pricing inputs, reports, and runtime provenance via `-mode metadata` |
| Settings | [`backend/cmd/settings/main.go`](../../backend/cmd/settings/main.go) | Printing the default settings with one environment's [changes](../architecture/configuration.md#change-a-setting) applied |

`cmd` packages should remain thin. Domain and use-case behavior belongs under `internal`; entry points should focus on composition and process lifecycle.
[`backend/cmd/internal/startup`](../../backend/cmd/internal/startup) holds the wiring they
share. `startup.Command` is each binary's whole lifecycle: it parses `-config` and the
binary's own flags (rejecting positional arguments), loads the configuration, cancels
the context passed to the binary's `Run` on SIGINT or SIGTERM, logs
`<name>_process_stopped` on failure, and returns the exit code, so every `main` is one
line and every `Run` is testable with an ordinary context. The package also covers
tracing setup and flush, serving a listener in the background, and stopping a
half-started process. Its `database` subpackage opens the PostgreSQL pool, kept separate
so the agent, which has no database access, never imports it.

### Which packages each binary links

Most `internal` packages are shared, so a package's folder doesn't say which process
runs it. The generated [component map](component-map.md) lists the binaries that link
each internal package, and the rules that keep them apart.

## Common change paths

### Add a battle API field

1. Decide whether the source of truth is `game.State`, `BattleRun`, or derived presentation data.
2. Update the service type/use case.
3. Update repository serialization or query scanning if persisted.
4. Update the handler response.
5. Document the field in [`openapi.yaml`](../architecture/openapi.yaml) and, when its
   behavior needs explanation, in the [HTTP API reference](../architecture/api.md).
   Handler tests fail while the document and the response differ; wrap the handler of a
   new test suite in
   [`openapitest.Handler`](../../backend/test/apicontract/openapitest/openapitest.go).
6. Update `frontend/src/features/battles/api/battles.ts`.
7. Update the consuming page/component and both backend/frontend tests.

### Add a plan field

1. Add it to `controller.PlanProposal`.
2. Add bounds and semantic validation.
3. Add it to the MCP submission schema/input mapping.
4. Apply it deterministically in `game.Match`.
5. Update scenario YAML if scripted/fallback values need it.
6. Update decision persistence, API/frontend types, display, and tests.

### Add a model provider

1. Add a provider adapter implementing `agents.TurnProvider` in [`internal/platform/agents/providers`](../../backend/internal/platform/agents/providers), or a CLI branch in [`internal/platform/agents/runner`](../../backend/internal/platform/agents/runner).
2. Extend profile validation and availability rules.
3. Extend the agent's default runner factory.
4. Add environment/configuration and deployment secret fields.
5. Add provider contract, refusal, usage, and tool-call tests.
6. Keep the MCP tool surface unchanged unless the domain contract itself changes.

### Add durable battle behavior

1. Add a new numbered migration with Up and Down sections; never edit one that may
   already be applied (see the [migration conventions](../architecture/database.md#migrations)).
2. Update repository interfaces only with operations required by a use case.
3. Implement guarded SQL using battle attempt and lease ownership where applicable.
4. Update service/worker behavior.
5. Add stale-owner, retry, and shutdown tests.

## Suggested reading order

### Learn the whole request-to-battle path

1. [`backend/internal/game/types.go`](../../backend/internal/game/types.go)
2. [`backend/internal/game/match.go`](../../backend/internal/game/match.go)
3. [`backend/internal/battle/service/service.go`](../../backend/internal/battle/service/service.go)
4. [`backend/internal/battle/worker/worker.go`](../../backend/internal/battle/worker/worker.go)
5. [`backend/internal/battle/repo/battles.go`](../../backend/internal/battle/repo/battles.go) and [`queue.go`](../../backend/internal/battle/repo/queue.go)
6. [`features/battles/pages/BattlePage.tsx`](../../frontend/src/features/battles/pages/BattlePage.tsx)

### Learn the AI decision path

1. [`backend/internal/ai/types.go`](../../backend/internal/ai/types.go)
2. [`backend/internal/battle/worker/decisions.go`](../../backend/internal/battle/worker/decisions.go), starting at `resolveDecisionWindow`
3. [`backend/internal/battle/repo/decisions.go`](../../backend/internal/battle/repo/decisions.go)
4. [`backend/internal/platform/agents/dispatch/claims.go`](../../backend/internal/platform/agents/dispatch/claims.go) (claims), then [`server.go`](../../backend/internal/ai/mcpserver/server.go) (tools)
5. [`backend/internal/platform/agents/worker/executor.go`](../../backend/internal/platform/agents/worker/executor.go)
6. [`backend/internal/ai/jobs/jobs.go`](../../backend/internal/ai/jobs/jobs.go)
7. [`backend/internal/platform/agents/runner/api.go`](../../backend/internal/platform/agents/runner/api.go)
8. [`backend/internal/platform/agents/providers/openai.go`](../../backend/internal/platform/agents/providers/openai.go), [`gemini.go`](../../backend/internal/platform/agents/providers/gemini.go) or [`anthropic.go`](../../backend/internal/platform/agents/providers/anthropic.go)

### Learn application composition

1. [`backend/cmd/server/main.go`](../../backend/cmd/server/main.go)
2. [`backend/internal/app/app.go`](../../backend/internal/app/app.go)
3. A feature's `api`, `service`, and `repo` packages in that order
4. The matching frontend API client and page

## Contribution workflow

Branch and pull-request rules live in [`AGENTS.md`](../../AGENTS.md#branches-and-pull-requests):
work branches start from the latest `origin/dev` and target `dev`; promotion to
`main` is a separate release. Run the checks in [continuous integration](ci.md)
before opening a PR, and complete the PR template's AI-assistance section required
by the [AI development policy](ai-development-policy.md). The skills in
[`.agents/skills/`](../../.agents/skills/) (linked for Claude Code from
`.claude/skills/`) cover ticket linking, PRs, CI triage, releases, docs, backlog
work and agent review; the shared ones are a submodule that a clone
[fetches separately](tooling-guide.md#agent-tooling). Every agent-authored
change is linked to a Notion ticket whose `AB-NN` ID appears in the branch name,
commit subjects and PR title. Docs describe current behavior with one owning doc
per topic; the rules and owners are in
[`AGENTS.md`](../../AGENTS.md#documentation-maintenance).

For a PR stack, each PR's review uses its actual target branch. Jenkins verifies
only PRs targeting `dev` or `main`, so a stacked PR needs verification after it is
retargeted to `dev`. CI evidence names both the tested head and target commit; a
pass for an older pair does not verify the current tree.
