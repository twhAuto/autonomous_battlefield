# OrdinalFrontier Codebase Guide

Use this guide to find where code lives and where to start a change. For runtime
boundaries, data flows, durability and security, see the
[system architecture](../architecture/system-architecture.md). The focused guides
own the detail:

- [Local setup](local-setup.md) and [continuous integration](ci.md): development environment and verification.
- [Backend guide](backend-guide.md): package ownership, persistence, configuration, AI execution, and a [feature map](backend-guide.md#feature-map) of where each cross-cutting feature's code and tests live.
- [Frontend guide](frontend-guide.md): feature ownership, shared contracts and styles.
- [Tooling guide](tooling-guide.md): scripts, test layout, platform automation and CI implementation.

On this page: [repository map](#repository-map) · [layers](#layers) · [executables](#executable-entry-points) ·
[infrastructure](#infrastructure-and-delivery-entry-points) · [change paths](#common-change-paths) ·
[reading order](#suggested-reading-order) · [contribution workflow](#contribution-workflow)

## Repository map

```text
autonomous_battlefield/
├── .agents/skills/             # Canonical ticket-linking, PR, CI, release, docs, and backlog skills
├── .claude/skills/             # Links to the canonical skills for Claude Code
├── .github/pull_request_template.md # PR sections, including the required AI-assistance record
├── backend/
│   ├── cmd/{server,engine,aigateway,agent,aieval}/ # Startup and command wiring
│   │   └── internal/startup/   # Flags, tracing, listener and pool wiring shared by cmd/*
│   ├── internal/
│   │   ├── battle/{api,service,catalog,worker,repo,resultcache}/
│   │   ├── faction/{api,service,repo}/
│   │   ├── league/{api,service,repo}/ # AI leagues; the league package holds the pure rules
│   │   ├── analytics/{api,service,repo}/ # Completed-battle summaries; the analytics package aggregates
│   │   ├── game/               # Deterministic state transitions
│   │   │   └── controller/     # Infrastructure-free controller contracts
│   │   ├── platform/agents/    # Agent code that knows nothing about the game: job dispatch,
│   │   │                       # the worker, runners, model profiles, providers and tokens
│   │   ├── ai/                 # Shared decision contracts; subpackages for validation, model
│   │   │                       # views, prompts, jobs, the AI gateway's tools and evaluations
│   │   ├── admin/              # Model-access handler, service, and repository
│   │   ├── members/            # Player membership and reconciliation
│   │   ├── generation/         # Faction background generation jobs and quotas
│   │   ├── apierror/           # Stable JSON error envelope and codes for /v1
│   │   ├── pagination/         # Cursors for lists ordered by creation time and ID
│   │   ├── signedtoken/        # HMAC signing for capability tokens and local session cookies
│   │   ├── observability/      # logging, metrics, tracing, requestid, redact (leaf packages)
│   │   └── ...                 # app, authn, config, httpapi, postgres
│   ├── test/                   # Cross-package tests and fixtures; no runtime code
│   │   ├── apicontract/        # openapi.yaml stays in step with served routes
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
│   ├── deploy/                # Kubernetes bases, overlays, policy, supply-chain and CLI VM assets
│   ├── ansible/               # Ubuntu host foundation, Vault inputs, control dependencies
│   ├── libvirt/               # Pinned Terraform VM, network and retained disks
│   ├── k3s/                   # Cluster settings and pinned platform assets
│   ├── jenkins/               # Auxiliary pipelines, job definitions and plugin pins
│   ├── local/                 # Standalone PostgreSQL, optional Redis and DBHub
│   └── aws/                   # AWS provisioning with Terraform
├── scripts/
│   ├── infra/                  # Server registration, inspection and Ansible entry point
│   ├── dev/                    # Dev cluster, local deployment, host agents and failure drills
│   ├── test/                   # Test runners, deployment and runtime assurance script tests
│   ├── ci/                     # Lint, builds, coverage summaries, image assurance
│   ├── cd/                     # Deployment, smoke checks, rollback
│   ├── perf/                   # k6 launcher and PostgreSQL query-plan measurement
│   ├── security/               # Security-test launcher
│   ├── ops/                    # Operational reports and production preparation
│   ├── review/                 # Codex/Claude cross-review runner
│   └── lib/                    # Shared script functions
└── docs/{game,developer,architecture,operations}/
```

## Layers

Every file belongs to one of four layers. The layer says what a file is for, not which
folder it is in. A few files are shared instead: both infra and the other layers need
them, so each side gets its own copy when infra moves out.

| Layer | What it holds |
| --- | --- |
| Infra | Where things run: servers, cluster, delivery, Jenkins, monitoring, backups |
| Platform | Shared services any game could use: identity, agent orchestration, shared service code |
| Game | The battlefield itself, with its images, Kubernetes files and settings |
| Dev tools | How it is built and checked: local environment, tests, AI evaluation, review tools |

The game may use the platform, but the platform should not use the game. Infra deploys
what the game publishes, and the game and its tools should not need infra files. This
keeps infra ready to move to its own repository. The
[tooling guide](tooling-guide.md#dev-tools) maps the dev tools to their folders.

Infra scripts look for the game's files and Git history in the checkout that
`BATTLEFIELD_APPLICATION_DIR` names, an absolute path. Without it they use their own
checkout. [`application-files.sh`](../../scripts/lib/application-files.sh) lists the
game's Kubernetes folders and combines them with infra's before a deployment renders them.
Pipelines that run the game's load and security scripts from that checkout set
`ASSURANCE_ARTIFACT_DIR`, so the reports land in the workspace they archive.

[`file-layers.txt`](../../scripts/test/file-layers.txt) gives each file its layer. It also
lists the links across the infra boundary: the ones that stay, and the ones still to be
removed. [`test-file-layers.py`](../../scripts/test/test-file-layers.py) runs with the
deployment checks. It checks the infra boundary only, not the one between platform and
game. It also renders all manifests with infra and the game in separate folders. It fails
when:

- a file has no layer: add a pattern for it;
- a file names a path across the infra boundary and the link is not listed: move the code
  to the side that needs it, or pass the value in;
- a shared file names a file of either side: pass the value in;
- the manifests differ or do not render from separate folders: read the game's file through
  `BATTLEFIELD_APPLICATION_DIR`;
- a pattern or a listed link is unused: remove its line;
- an infra script, Ansible role or Jenkins job names a model, a player role or a part of the
  game: read the value from the game's settings, or move the code to the game.

## Executable entry points

The backend has six commands in one Go module: four runtime processes and two offline commands, for AI evaluation and deployed settings. The application image contains the four runtime binaries.

| Process | Entry point | What the entry point owns |
| --- | --- | --- |
| API | [`backend/cmd/server/main.go`](../../backend/cmd/server/main.go) | Flags, configuration, migrations, PostgreSQL startup, catalog loading, application wiring, HTTP lifecycle |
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

## Infrastructure and delivery entry points

Production runs these entry points from [`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra).
This repository has copies for the local cluster and the tests; image signing and evidence
belong to its own pipeline. Each area has one entry point and one runbook. The
[server rebuild contract](../operations/server-rebuild-contract.md) connects them to
state ownership and recovery; the [tooling guide](tooling-guide.md#platform-automation)
lists their helpers, offline tests and disposable rehearsals.

| Area | Entry point | Jenkins job | Runbook |
| --- | --- | --- | --- |
| Ubuntu host foundation | [`scripts/infra/server.sh`](../../scripts/infra/server.sh) → `infra/ansible/site.yml` | `battlefield-platform/host` (`infra/jenkins/Jenkinsfile.platform`) | [Server bootstrap](../operations/server-bootstrap.md), [platform jobs](../operations/platform-jobs.md) |
| Jenkins | `server.sh ci-*` → `scripts/infra/ci-bootstrap.py`, `infra/ansible/ci.yml` | None; runs outside Jenkins | [CI bootstrap](../operations/ci-bootstrap.md) |
| K3s VM | `scripts/infra/vm.py` → `infra/libvirt` (Terraform) | `battlefield-platform/vm` (`Jenkinsfile.vm`) | [K3s VM](../operations/k3s-vm.md) |
| K3s platform | `scripts/infra/k3s.py` → `infra/ansible/k3s.yml`, `infra/k3s/` | `battlefield-platform/k3s` (`Jenkinsfile.k3s`) | [K3s platform](../operations/k3s-platform.md) |
| Application delivery | [`scripts/cd/check-release.py`](../../scripts/cd/check-release.py), `deploy.sh`, `smoke-test.sh`, `rollback.sh` | `battlefield-platform/delivery` (`Jenkinsfile.delivery`) | [Release pin](../operations/jenkins.md#release-pin), [deployment](../operations/deployment.md), [K3s delivery](../operations/k3s-delivery.md) |
| Production monitoring | `scripts/infra/observability.py` → `scripts/cd/observability.sh` | `battlefield-platform/observability` (`Jenkinsfile.observability`) | [Observability operations](../operations/observability.md#change-production-monitoring) |
| Image signing and evidence | `scripts/ci/` publish, scan, attest and sign scripts | `main` build (`Jenkinsfile`) | [Supply chain](../operations/supply-chain-runbook.md) |
| CLI worker VM | `scripts/infra/cli-vm.py` → `infra/ansible/cli-vm.yml` | None | [CLI VM platform](../operations/cli-vm-platform.md) |
| CLI worker services | `server.sh cli-*` → `scripts/infra/cli-bootstrap.py`, `infra/ansible/cli.yml` | None | [CLI bootstrap](../operations/cli-bootstrap.md) |
| CLI worker repair and upgrade | `scripts/infra/cli-worker.py` | `battlefield-platform/cli` (`Jenkinsfile.cli`) | [CLI worker operations](../operations/cli-worker.md) |
| Cloudflare tunnel, DNS and Access | `scripts/infra/cloudflare.py` → `infra/ansible/cloudflare.yml` | None | [Cloudflare platform](../operations/cloudflare-platform.md) |
| Local HTTPS and retained CA | `scripts/infra/https.py` → `infra/ansible/https.yml` | None | [Local HTTPS](../operations/local-https-platform.md) |

Application delivery never runs host, VM, K3s, monitoring, CLI, Cloudflare or HTTPS
provisioning; it only runs read-only CLI worker and monitoring checks. Those are
reviewed, operator-started workflows that coordinate with production rollout through the
shared host operator lock (`scripts/infra/operation-lock.py`).

## Common change paths

### Add a battle API field

1. Decide whether the source of truth is `game.State`, `BattleRun`, or derived presentation data.
2. Update the service type/use case.
3. Update repository serialization or query scanning if persisted.
4. Update the handler response.
5. Document the field in [`openapi.yaml`](../architecture/openapi.yaml) and, when its
   behavior needs explanation, in the [HTTP API reference](../architecture/api.md).
   The contract test checks routes, not field shapes.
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
4. [`backend/internal/platform/agents/dispatch/claims.go`](../../backend/internal/platform/agents/dispatch/claims.go) (claims), then [`queues.go`](../../backend/internal/ai/mcpserver/queues.go) (what a claim holds) and [`server.go`](../../backend/internal/ai/mcpserver/server.go) (tools)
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
`.claude/skills/`) cover ticket linking, PRs, CI triage, releases, docs and backlog
work, and [cross-review](cross-review.md) covers agent review. Every agent-authored
change is linked to a Notion ticket whose `AB-NN` ID appears in the branch name,
commit subjects and PR title. Docs describe current behavior with one owning doc
per topic; the rules and owners are in
[`AGENTS.md`](../../AGENTS.md#documentation-maintenance).

For a PR stack, each PR's review uses its actual target branch. Jenkins verifies
only PRs targeting `dev` or `main`, so a stacked PR needs verification after it is
retargeted to `dev`. CI evidence names both the tested head and target commit; a
pass for an older pair does not verify the current tree.
