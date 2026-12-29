# Continuous integration for contributors

Use this guide to understand pull-request checks, diagnose failures and reproduce
checks locally. Controller, agent, credential and production-delivery procedures
are in [Jenkins operations](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md).

The repository owns its pipeline in `Jenkinsfile`. GitHub stores the source;
the local Jenkins Multibranch job discovers branches and pull requests through
periodic scans, checks out the exact commit, and executes the pipeline on an
agent. A public Jenkins installation can use a GitHub webhook instead.

```text
Pull request targeting dev or main
          |
          `--> lint, test with coverage, publish a GitHub Coverage check,
               render, build immutable images, and scan

Merge into main
          |
          `--> regenerate coverage, build the changed images, scan both,
               sign, and publish the release file

Merge a changed release pin
          |
          `--> migrate, deploy, smoke test, and rollback on failure
```

The diagram summarizes the split; [pull-request verification](#pull-request-verification),
the [main build](#main-build) and [production delivery](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#production-delivery)
list the current gates, publication, and verification stages.

The `Jenkinsfile` groups the first two paths under `PR verification` and
`Main release`; a [separate job](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#release-pin) runs the third. Jenkins still displays the inactive parent stage as skipped so
the branch decision remains auditable, but it does not execute that parent's
nested stages.

PRs targeting `dev` or `main`, `main` builds, delivery and assurance all run on the shared
`battlefield-production` agent; see the
[shared-agent tradeoff](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#shared-ci-and-production-agent).
Pushes to `dev` and work branches run no pipeline: a merged `dev` head is first
built by the next `dev`→`main` promotion PR.

The `main` ruleset requires a pull request and the `Jenkins` and `Coverage` checks,
and blocks direct pushes; Jenkins sees a `main` update rather than a distinct "PR
merged" event, so that rule is what makes a `main` update equivalent to an approved
merge. `dev` has no ruleset: work branches still open
pull requests into `dev`, but Jenkins results there are advisory and maintainers
may push directly. See [branch protection](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#branch-protection).

Work branches start from the latest fetched `origin/dev` and open PRs into `dev`
([agent branch guidance](../../AGENTS.md#branches-and-pull-requests)). A
`dev`-to-`main` promotion is a separate release PR. After it merges, bring `dev` up
to date so the next promotion contains only new work:

```bash
git switch main
git pull --ff-only origin main
git switch dev
git merge main
git push origin dev
```

## Pull-request verification

For a pull request targeting `dev` or `main`, the pipeline performs:

1. Clean checkout of the exact GitHub commit.
2. Parallel Go lint, isolated PostgreSQL-backed tests (coverage and race checks),
   frontend format check, lint, coverage and build, source security and policy
   validation, fuzz smoke, deterministic AI evaluation, and deployment-script checks.
3. Publication of the GitHub `Coverage` check.
4. Local image builds, frontend container startup/static-asset verification and
   vulnerability scans, without publication or production credentials.

Step 2 runs for one build at a time; see
[concurrency](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#concurrency). While it runs, the build
samples the agent every five seconds into the archived `artifacts/host-load.tsv`:
load average, CPU busy and I/O-wait shares, available memory, swap in use, and the
kernel's pressure figures for CPU, memory and I/O (the share of the last ten
seconds in which some task waited for that resource). The stage ends by printing
the averages and peaks in a line starting `Host load over`. When a check fails
on a time limit, compare that line with a build that passed. High CPU or memory
pressure means the checks competed for the host. The cause can be another build
or host workload, or the change under test using more CPU or memory, so check
which before rerunning.

Backend integration packages run concurrently against the disposable PostgreSQL
database. Migration fixtures use the same advisory lock as startup, including
tests that upgrade or downgrade selected versions. Separate schemas alone do not
isolate shared role/grant changes. A failed backend test stops the coverage run;
the published `Unavailable` backend coverage result is not evidence of a low
coverage percentage. Inspect the failing test before changing any coverage gate.

Scripts, pipelines, Kubernetes files and docs are checked by
`./scripts/test/test-deployment.sh` on both PR and `main` builds, with fixtures and no
production secrets. It covers the local deployment, image build, signing and release
file, the Jenkins pipelines, alert rules, deployed settings and internal documentation
links and anchors. The scripts that run production are checked in
[`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#pull-requests-of-this-repository).

## Main build

A merge into `main` builds and signs a release but deploys nothing. The build runs:

1. Clean checkout, Go lint, backend and frontend coverage, source security,
   deterministic AI evaluation and deployment-script checks.
2. Publication of images to GHCR, [reusing](releases.md#image-reuse) those whose sources
   did not change, scanning of both images, and frontend startup and static-asset
   verification of the exact pulled digest, then attestation, signing and verification of
   the new images.
3. Publication of the signed [release file](releases.md#release-file).

## What the pipeline runs

This section explains the tools and checks behind the stages above, for
diagnosing a failure. Agent setup and credentials are in
[Jenkins operations](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md).

### Pinned tools and registry access

Security scanners, Kubeconform, Conftest, Syft, Cosign, ORAS, k6 and ZAP run from
the images pinned by digest in `scripts/ci/tool-versions.env`
([image pins](#image-pins)), which is also the
default Trivy pin for local image scans (`TRIVY_IMAGE` overrides it locally).
Frontend dependencies install with `npm ci --ignore-scripts` in the pipeline and the
frontend image, so no dependency's install script runs; a dependency that needs one
fails there. The
source-security stage renders the game's Kubernetes files and runs the schema and policy
checks on them on both PR and `main` builds; the deployment-script checks exercise the
local deployment and the scanner launchers separately.
`SECURITY_ARTIFACT_DIR` relocates the security reports, including the rendered
manifest that Trivy and Conftest consume.

Pipelines place `GOCACHE`, `GOTMPDIR` and temporary files in Jenkins's
workspace-associated temporary directory, share that Go cache across parallel
stages, and remove it before archiving build evidence.

`main` builds publish to the private GHCR packages
`autonomous-battlefield-backend` and `autonomous-battlefield-frontend`, which
inherit repository access. The publishing script creates or reuses a
`docker-container` Buildx builder named `battlefield-jenkins`; that driver keeps
BuildKit SBOM and provenance attestations even when the daemon uses the classic
image store. Provenance is emitted as SLSA v0.2 so the extracted predicate matches
Cosign's `slsaprovenance` schema.

Cosign publishes each signature and signed attestation as a v3 OCI 1.1 referrer
and also as a legacy digest-tag mirror. The referrers are the portable promotion
evidence; the mirror exists because the pinned Kyverno 1.15 admission verifier
discovers `.sig` and `.att` tags, not referrer-only evidence. Both forms are signed
with the same Jenkins-managed key and cover the same digest.

[`scripts/ci/with-ghcr-auth.sh`](../../scripts/ci/with-ghcr-auth.sh) gives
publishing, image scanning and startup checks, and signing a mode-700 temporary
`DOCKER_CONFIG`. It logs in through standard
input, forwards arguments and exit status, and removes the credentials on success,
failure or cancellation, so GHCR credentials never reach the agent's
`~/.docker/config.json`. Docker may still warn that the temporary configuration is
unencrypted. `BUILDX_CONFIG` stays on the agent so the named builder can be reused.
[`test-registry-auth.sh`](../../scripts/test/test-registry-auth.sh) checks this
lifecycle with a stub Docker command and never contacts a registry.

### Image pins

Dockerfile base images, CI tool images and the images in the Kubernetes files are pinned by
digest. A moved upstream tag, or an image retagged in the shared Jenkins agent's Docker cache
by another build, therefore cannot change what they run, and rebuilding an old revision uses
the same content.

- Every `FROM` in `backend/Dockerfile` and `frontend/Dockerfile` names its base
  image by digest only (`name@sha256:<digest>`). The line above records the tag the
  digest was resolved from, as `# Base image: name:tag`. Tag and digest are not
  combined on the `FROM` line, because Docker ignores the tag there.
- Every `*_IMAGE` in `scripts/ci/tool-versions.env` and every third-party `image:`
  in `infra/deploy` and `infra/local/cluster` is `name:tag@sha256:<digest>`. The tool images
  include Cosign, Syft, ORAS and Crane, which receive the signing key and registry
  credentials. Images built from this repository are exempt: deployments replace
  them with the images they deploy.
- The Compose file for standalone services (`infra/local/compose.yaml`) refers to images by
  tag and is not covered.

`test-base-image-pins.py` fails on any unpinned image above or on a missing or mismatched
base-image tag comment.

Nothing updates the digests automatically. Refresh them when
`scripts/ci/scan-published-images.sh` reports a fixable vulnerability in a base
image, when moving to a new tag, and at least monthly:

1. Run `scripts/dev/check-base-image-pins.py` on a machine with Docker Buildx and
   registry access. It resolves each recorded tag's multi-platform index digest and prints
   `CURRENT` or `STALE` for every pin without editing files. It exits 1 if any pin is stale
   and 2 if a tag cannot be resolved.
2. Replace the digest, and the tag if moving to a new one; `docker buildx
   imagetools inspect name:tag` prints a new tag's digest.
3. Run `./scripts/test/test-deployment.sh`, then raise the change as a normal PR
   so Jenkins rebuilds and rescans the images.

`ordinalfrontier-infra` pins [its own images](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/supply-chain-runbook.md#image-pins).

### Image naming and source metadata

Publication and policy rendering share the image repository defaults in
`scripts/lib/image-metadata.sh`. `REGISTRY_NAMESPACE` changes the namespace, and
`PUBLISHED_BACKEND_IMAGE` and `PUBLISHED_FRONTEND_IMAGE` override individual
repository names, which must omit tags, digests and wildcards. Registry
credentials must still grant access to the chosen repositories.

Image source labels come from Git `origin`, normalizing HTTPS and common SSH URLs;
`SOURCE_URL=https://github.com/your-org/your-repo` overrides the label.
Credential-bearing or unsupported URLs are rejected without printing them.
Publishing requires a source URL; local builds without an origin omit the label.

With stub commands, `test-image-metadata.sh` runs the real build and publish scripts,
covering repository overrides, source metadata and invalid input.
`test-docker-context.sh` builds synthetic scratch contexts to check that each component
excludes local environment files while keeping source and examples. PR and `main` builds
run both.

### Go lint

`scripts/ci/lint-go.sh` runs gofmt, `go vet`, golangci-lint and gocognit in that
order and stops at the first that fails. It pins the golangci-lint and gocognit
versions and holds the cognitive-complexity limit, which covers test files too.
[`backend/.golangci.yml`](../../backend/.golangci.yml) selects the analysers for
unchecked errors, ineffective assignments, unused code and common mistakes, sets the
line-length limit for source and test files, and gives the reason for each exception.
gofmt does not wrap lines, so split a long call or literal into one item per line and
a long string into joined parts.

### Source security

The source-security stage archives Go vulnerability findings in `govulncheck.json`
and evaluates that report with govulncheck's text converter. Reachable findings,
scanner errors and conversion errors fail the gate; `govulncheck.txt` contains the
readable summary. JSON-mode exit status alone does not enforce vulnerability findings.

The stage also runs a full npm audit from a digest-pinned Node container.
If the npm advisory endpoint is still unavailable after a bounded retry,
the stage requires a passing Trivy lockfile scan of all frontend dependencies,
including development and unfixed vulnerabilities. A definitive npm vulnerability
report is never replaced by that fallback. The archived `npm-audit-mode.json`
records which path supplied the evidence, and npm debug logs are archived under
`artifacts/security/npm-logs/` (paths printed by npm are inside the container).

The Trivy source scan skips the generated `artifacts`, `frontend/coverage`,
`frontend/playwright-report` and `frontend/test-results` directories, because
Vitest creates and removes temporary coverage files during the parallel frontend
stage. Scanning them can otherwise fail with
`stat frontend/coverage/.tmp/coverage-*.json: no such file or directory`. Frontend
source and lockfiles stay in the scan.

### Browser tests and reports

Vitest runs with at most two workers and a 15-second per-test timeout
(`frontend/vite.config.ts`), and Testing Library's async queries wait up to five
seconds (`frontend/src/test/setup.ts`). That gives DOM tests headroom while other
builds share the agent; every assertion and the 80% coverage gates still apply.

Both frontend stages install the lockfile-matched Chromium with
`npx playwright install chromium` and run the browser suite after coverage and
build. The suite starts a Vite server on port 4173, intercepts every API route with
deterministic fixtures, and covers desktop and mobile Chromium with one worker in
CI; it needs no shared database or live AI. Each stage then asserts
`test -s playwright-report/index.html`, so a run without a report fails in the
stage.

The stages start the suite with
[`run-e2e.sh`](../../scripts/test/run-e2e.sh), which uses bubblewrap to give it a
network of its own with only a loopback interface. Containers that start or stop on
the agent change the host's network interfaces, and Chromium would otherwise drop
its open requests with `ERR_NETWORK_CHANGED`, even those to `127.0.0.1`. A browser
test therefore cannot reach the internet or a service on the host. To see the
failure and the isolation side by side, run
`../scripts/test/rehearse-e2e-network.sh` from `frontend/`.

An always-run post step archives `frontend/test-results/**/*`, including failure
screenshots and traces, and allows an empty archive because those paths depend on
which stages ran. `frontend/playwright-report/**/*` is archived separately, only
when `index.html` exists, and does not allow an empty archive. Builds that never
reach the frontend stages log that no report was produced.

### k6 and ZAP networking

Development k6 and ZAP containers use host networking on the Linux agent and map
`battlefield.localhost` to `127.0.0.1`, matching kind's loopback-only gateway, so
the Docker daemon must run on the agent's host. Both run with the invoking user's
UID and GID so their bind-mounted reports stay writable and owned by Jenkins; ZAP
uses container-local `/tmp` for its home and working directory. Both test the address
of the [registered cluster](local-setup.md#wsl-setup-and-normal-use).

`./scripts/test/test-runtime-assurance.sh` checks launcher networking, report
ownership and failure propagation without starting scanners or contacting a deployment.
Production has [its own load test and scan](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#production-k6-and-zap).

## Frontend image checks

Both PR and main deployment-script checks run
`./scripts/test/test-frontend-image.sh`: it copies tracked frontend inputs into a
private temporary context with files `0600` and directories `0700`, builds the
actual Dockerfile, verifies startup, and proves that an unreadable template and a
Content-Security-Policy allowing scripts from any source are rejected.
It needs Docker with BuildKit and access to the configured base-image/package
registries; it uses the default daemon-backed builder and removes its child image
before the parent and temporary files. It deliberately runs for every PR/main
quality check, whatever changed, to exercise startup
independently of the real checkout modes. BuildKit can reuse this regression's
cache across runs.

`scripts/ci/verify-frontend-image.py IMAGE` checks an already-local image as UID/GID
101 with a read-only root filesystem, dropped capabilities, no new privileges,
and the production writable paths in temporary filesystems. It publishes no ports,
uses no application credentials and disables container networking. Its resolver
input is pinned to loopback so host DNS changes cannot invalidate this isolated
check. It checks all three Kubernetes probes, the built index and its JavaScript/CSS entry assets over
loopback HTTP. The index must hold no inline script or style, and it and every
entry asset must carry the expected Content-Security-Policy, whose `connect-src`
adds the image's `CSP_API_ORIGIN` when set. PR/local image builds invoke it after building the frontend; main
pulls and checks the scanned frontend digest before signing or rollout. Failures
print Docker diagnostics and bounded container logs and remove only that check's
container. The published-image gate removes digest references it pulled solely for
verification on success or failure, while retaining references already present on
the agent. Cleanup failure emits a warning. These image checks do not verify the API proxy or replace Kubernetes deployment smoke tests.

## Run local build and deployment checks without Jenkins

After [dev environment setup](local-setup.md#wsl-setup-and-normal-use) and
committing the intended source so the worktree is clean:

```bash
./scripts/ci/lint-go.sh
./scripts/test/with-test-postgres.sh ./scripts/test/test-go-coverage.sh
(cd frontend && npm ci --ignore-scripts && npm run format:check && npm run lint && npm test -- --coverage && npm run build)
./scripts/dev/deploy-local.sh
./scripts/ci/scan-images.sh "$(git rev-parse HEAD)"
```

These commands exercise local build/deploy checks after dev environment setup;
they do not publish, sign, or verify production registry artifacts or validate Jenkins
Declarative Pipeline syntax. Use the configured Jenkins Multibranch job for the
final `Jenkinsfile` validation.

### Coverage gate details

This section owns the coverage rule; other guides link here.

```bash
./scripts/test/with-test-postgres.sh ./scripts/test/test-go-coverage.sh
(cd frontend && npm test -- --coverage)
```

Jenkins runs `./scripts/test/test-backend.sh` under the same harness, which runs
`test-go-coverage.sh` and then the Go race checks. The race detector reports only
memory shared between goroutines, so in the race run, engine and catalog tests that
play a whole battle in one goroutine skip themselves (`skipSequentialBattleUnderRace`
in `internal/game` and `internal/battle/catalog`), and the parallel map sweep plays
only each map's first 100 transitions. The coverage run plays all of them in full.
Mark any new long single-goroutine battle test the same way; under the race detector
it can take minutes on the shared agent. Start a focused change with the affected
package's tests, and run the applicable gate before declaring it complete.

Backend Go statement coverage must be at least 80% in aggregate across the
module, as reported by the `total:` line from `go tool cover`. The gate is a
single repository-wide number, not a per-package floor, so thin wiring in
`cmd/*` may sit below 80% while the module passes. A low
per-package figure is not a gate failure, and the aggregate is not licence to
leave new behavior untested. Frontend statements, branches, functions and lines
must each be at least 80%.

Backend integration tests skip themselves unless `TEST_DATABASE_URL` is set, so
code exercised only by those tests stays uncovered. Always measure through
`with-test-postgres.sh`, which starts a throwaway PostgreSQL container and exports
`TEST_DATABASE_URL` and its exact `TEST_POSTGRES_CONTAINER_ID` for the wrapped
command. `test-go-coverage.sh` rejects a missing database URL before running Go,
so a coverage invocation cannot silently omit database-backed tests. The harness
requires Docker; if it cannot run, report that CI-equivalent coverage was not
verified. The supported coverage command cannot produce a figure without the
harness-provided database; a plain Go test run is not equivalent evidence.

### Source-security failures

The source-security stage logs each failed check and its report path. Inspect the
matching file under the build's archived `artifacts/security/` directory to
separate dependency findings from rendered-manifest or workload-policy failures.

## Observability rule checks

Run `./scripts/test/test-prometheus-rules.sh` to check the Prometheus recording
and alert rules with `promtool`. It requires Docker and uses the deployed
Prometheus image. The fixtures cover both healthy traffic with no 5xx series
and failing traffic. The deployment regression suite includes these checks.
