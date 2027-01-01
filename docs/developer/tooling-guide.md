# OrdinalFrontier Tooling Guide

[Codebase index](codebase-guide.md) · [System architecture](../architecture/system-architecture.md)

This guide maps scripts to their purpose and tests. The scripts that run servers, the
cluster and delivery are in `ordinalfrontier-infra`, with
[their own guide](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/developer/tooling-guide.md).

## Dev tools

These files run the game on a workstation and check it. They form the dev tools
[layer](codebase-guide.md#layers).

| Group | Location | Start with | Guide |
| --- | --- | --- | --- |
| Local environment | `scripts/dev/`, `infra/local/`, `infra/deploy/kind.yaml` | `create-kind-cluster.sh`, `deploy-local.sh` | [Local setup](local-setup.md) |
| Checks | `scripts/test/`, `backend/test/`, and lint and security scans in `scripts/ci/` | `with-test-postgres.sh`, `lint-go.sh`, `test-deployment.sh` | [Contributor CI](ci.md) |
| AI evaluation | `backend/cmd/aieval`, `backend/evals/`, `backend/internal/ai/eval/` | `aieval` | [AI comparisons](ai-comparisons.md) |
| Load and security tests | `backend/test/performance/`, `scripts/perf/`, `scripts/security/` | `run-k6.sh`, `zap-baseline.sh` | [Battle diagnostics](battle-diagnostics.md) |
| Agent workflow | `AGENTS.md`, `.agents/` | `skills.py`, `shared-files.py` | [Agent tooling](#agent-tooling) |

Put a new tool in its group's folder. No service that runs in production may depend on
a dev tool, which [`test/boundaries`](../../backend/test/boundaries/boundaries_test.go) checks
for Go packages, and a dev tool must not store production credentials.

## Local cluster scripts

[`local-cluster.sh`](../../scripts/dev/local-cluster.sh) reads the registration of the
local cluster, refuses variables that point somewhere else, and compares the cluster's
identity with the registered one. Every script that works on the cluster sources it,
including `run-k6.sh` and `zap-baseline.sh`.
[`local-settings.cjs`](../../scripts/dev/local-settings.cjs) checks `.env` against the
[settings list](../architecture/configuration.md#change-a-setting) and prints it as
Kubernetes Secrets, and [`add-database-logins.cjs`](../../scripts/dev/add-database-logins.cjs)
gives each component a login in an `.env` that lacks one. `test-dev-environment.py` and
`local-settings.test.cjs` run them with stand-ins for Docker and Kubernetes. See
[local setup](local-setup.md) for the commands and the
[configuration model](../architecture/configuration.md) for the files.

## Deployment code

[`infra/deploy/base`](../../infra/deploy/base) holds the game's own Kubernetes files:

- `application/`: the Deployments, Services and network policy of the API, engine, agent,
  AI gateway and frontend, with `ingress.yaml` for external routing, `api-hpa.yaml` for
  autoscaling, and `api-pdb.yaml` and `frontend-pdb.yaml` for disruption budgets;
- `migration/`: the migration Job;
- `application-settings/`: the generated [ConfigMap](../architecture/configuration.md#change-a-setting);
- `application-route/`: the gateway routes;
- `application-monitoring/`: the alert rules and dashboards.

[`infra/deploy/overlays/local`](../../infra/deploy/overlays/local) holds what differs on
Kind, and [`infra/local/cluster`](../../infra/local/cluster) what the game needs around it
there: the namespace, PostgreSQL and the gateway.
Production combines the same base folders with
[its own overlays](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/deployment.md#overlays).

[`deploy-local.sh`](../../scripts/dev/deploy-local.sh) is the development entry point;
[Deploy a revision](local-kubernetes.md#deploy-a-revision) lists its stages.
[`run-k8s-cli-agent.sh`](../../scripts/dev/run-k8s-cli-agent.sh)
bridges authenticated host subscription CLIs to a Kubernetes MCP service.

## Images and registry

- [`scripts/ci/with-ghcr-auth.sh`](../../scripts/ci/with-ghcr-auth.sh) owns temporary
  GHCR login and cleanup for the Jenkins pipeline;
  [`test-registry-auth.sh`](../../scripts/test/test-registry-auth.sh) checks credential
  isolation, forwarding, failures and cancellation without registry access.
- [`scripts/lib/image-metadata.sh`](../../scripts/lib/image-metadata.sh) owns published
  repository defaults, policy reference validation and source-URL normalization;
  `test-image-metadata.sh` checks publishing with stubs. `test-image-signing.py` exercises
  publication's signatures.
- [`scripts/ci/publish-release-file.py`](../../scripts/ci/publish-release-file.py)
  publishes and signs the
  [release file](releases.md#release-file),
  and [`scripts/ci/reuse-images.py`](../../scripts/ci/reuse-images.py) reads the latest
  one to find [images to reuse](releases.md#image-reuse).
  `scripts/lib/release_file.py` holds the file's format. `test-release-file.py` and
  `test-image-reuse.py` run both sides with stubs.
- `scripts/ci/generate-ai-manifest.sh` combines runtime metadata with a digest of the
  Git-tracked files under `backend/evals` ([AI manifest](releases.md#ai-manifest));
  `test-ai-manifest.py` covers reproducibility and corpus identity.
- `scripts/ci/verify-frontend-image.py` starts a built frontend image with production
  filesystem and user restrictions and checks its probes, assets and
  Content-Security-Policy;
  `test-frontend-image.sh` builds the real Dockerfile from private-permission inputs.
- `test-doc-links.py` fails on a tracked Markdown link to a missing file or heading
  anchor (GitHub slug rules); external URLs, code and HTML comments are skipped.
- `test-base-image-pins.py` requires every Dockerfile base image, CI tool image and
  third-party workload image to be pinned by digest; `scripts/dev/check-base-image-pins.py`
  reports stale pins on demand. See [image pins](ci.md#image-pins).

## Testing layout and expectations

Tests are colocated with their Go or React implementation. The codebase includes:

- pure domain tests for map rules, combat, economy, and determinism;
- service tests for validation and use cases;
- PostgreSQL adapter tests with mocked query behavior and integration coverage;
- worker tests for leases, cancellation, decisions, fallback, pause/resume, and stop;
- provider, MCP, runner, profile, and capability tests;
- HTTP contract/status tests;
- React component and typed API-client tests.

Go tests assert with plain `if` statements and `t.Fatal`. The
[Go lint](ci.md#go-lint) complexity limit applies to test code too, so a long test
is split into named `check…` helpers with `t.Helper()` rather than hiding branches
in an assertion wrapper. Run `./scripts/ci/lint-go.sh` before pushing. Component
tests verify accessibility roles from labelled sections and native `output` elements
rather than redundant explicit role attributes.

Other test locations:

- Package PostgreSQL integration tests sit beside their adapters and need
  `TEST_DATABASE_URL`, which the isolated harness supplies. `test-database-harness.py`
  checks the harness's admission and query-plan target validation with command doubles.
- `scripts/test/` holds reusable runners and deployment-script tests; invoke them
  directly. `scripts/ci/` owns build, analysis and assurance commands.
- `test-security-launchers.sh` checks scanner artifact paths, failure propagation
  and the shared Trivy pin with scanner stubs.
- Performance scenarios and SQL fixtures live in `backend/test/performance`, with
  launchers in `scripts/perf`. AI cases live in `backend/evals`; see
  [AI comparisons](ai-comparisons.md). Browser tests live in `frontend/e2e`, with
  deterministic API fixtures and desktop/mobile Chromium projects.

Coverage thresholds and commands are in
[coverage gate details](ci.md#coverage-gate-details).

Frontend Vitest runs use at most two workers, configured in
`frontend/vite.config.ts`, to limit CPU contention with Jenkins's parallel Go,
fuzz, and security checks. Each test has a 15-second timeout as a hang guard, not
a performance benchmark. Testing Library async queries and `waitFor` use a
five-second deadline configured in `frontend/src/test/setup.ts`. Long interaction
sequences, such as battle-history pagination, get separate tests so each has its
own timeout budget on the shared agent.

## Agent tooling

The [wh-dev-tools](https://github.com/twhAuto/wh-dev-tools) repository owns the files that
all OrdinalFrontier repositories use for agent work, such as the shared section of
`AGENTS.md` and the pull request template. This repository holds a copy of one version.
`.shared-files.json` names that version and lists the files. Change them there, then copy
the merged version with `python3 scripts/dev/shared-files.py update`. The deployment checks
run `shared-files.py check`, which fails when a copy was edited here.

The shared skills, including cross-review, are a submodule in `.agents/shared-skills`, and
`.agents/skills/` links the ones that this repository uses. A normal clone does not fetch
them. Run these once in a clone, so that it and its new worktrees have them:

```bash
git submodule update --init .agents/shared-skills
python3 .agents/shared-skills/skills.py setup
```

[wh-agent-skills](https://github.com/twhAuto/wh-agent-skills) explains how to change a skill,
move the pinned version and remove a worktree. CI does not need the skills and does not fetch
them.

Codex and Claude Code 2.1.277 or newer load the shared `AGENTS.md` rules at startup;
the repository has no `CLAUDE.md`, so older Claude Code sessions start without them.

## Container build contexts

Image builders use `backend/` and `frontend/` as separate Docker contexts.
Each component owns its `.dockerignore`; root exclusions do not apply to those
contexts. Both exclude `.env`, `.env.*`, and nested equivalents while retaining
`.env.example`. Local credentials and Vite overrides must not enter builder layers.
`./scripts/test/test-docker-context.sh` verifies these boundaries with synthetic
files and scratch images; it requires Docker but no registry pulls or credentials.
Jenkins runs it during PR deployment checks and the main deployment-scope stage,
separately from the offline deployment-script suite.
