# Local Kubernetes deployment

Use this walkthrough to deploy and inspect the application on the development
Kind cluster from WSL. Start with [local setup](local-setup.md) to register the
cluster and prepare `.env`; this page covers the individual stages behind
`./scripts/dev/deploy-local.sh`. Production delivery is described in
[`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/deployment.md).

The recommended local cluster is [`kind`](https://kind.sigs.k8s.io/docs/user/quick-start/),
which runs Kubernetes nodes as Docker containers.

## Prerequisites

From WSL, confirm Docker and `kubectl` are usable:

```bash
docker info
kubectl version --client
```

If `docker info` cannot reach the daemon, start Docker Desktop and enable its
WSL integration for the current distribution before continuing.

### Install kind

With Go already installed, install the current pinned `kind` release:

```bash
go install sigs.k8s.io/kind@v0.32.0
export PATH="$(go env GOPATH)/bin:$PATH"
kind version
```

Add the Go binary directory to the shell profile if it is not already on
`PATH`. The upstream quick-start page should be used when intentionally updating
the pinned version.

## Register or resume the dev cluster

Follow the [local setup guide](local-setup.md) to register the existing
cluster, prepare independent dev secrets, and deploy. For a stopped or absent
dev cluster, `./scripts/dev/create-kind-cluster.sh` starts existing nodes or creates
a first cluster. It never recreates a registered cluster and rejects `--recreate`.

The dedicated kubeconfig uses context `battlefield-dev`. Production uses
`battlefield-production` on the server; neither deployment depends on your
current kubectl context. The dev Kind cluster keeps the name `battlefield`;
production uses the separate K3s VM.

## Prepare dev secrets and model providers

After registering dev, run `./scripts/dev/prepare-dev-secrets.sh`. It preserves
existing PostgreSQL credentials and creates independent authentication and
capability secrets in the project-root `.env`; an existing `.env` is never
overwritten. `./scripts/dev/deploy-local.sh` renders separate Kubernetes Secrets
from `.env` and restarts application pods. [Local setup](local-setup.md#application-settings)
describes the authentication modes and secret sizes, and the
[configuration model](../architecture/configuration.md#file-layout) the file
layouts. Keep `BATTLEFIELD_AUTH_COOKIE_SECURE=false` for the loopback HTTP gateway.

New provider profiles start unavailable, so scripted battles need no provider
credentials. The deployment reuses `DATABASE_URL` for the AI gateway when `.env`
has neither `AI_GATEWAY_DATABASE_URL` nor its pre-rename name `MCP_DATABASE_URL`;
production must use the restricted login described in
[database access](../architecture/database.md#the-battlefield_ai_gateway-role).
To enable an API provider, edit `.env` using [`.env.example`](../../.env.example):
add the provider key, and set that provider's `*_PROFILE_AVAILABLE` to
`true`.

### Subscription CLIs

Keep `CODEX_CLI_PROFILE_AVAILABLE`, `GEMINI_CLI_PROFILE_AVAILABLE` (which controls
Antigravity) and `CLAUDE_CLI_PROFILE_AVAILABLE` `false` in `.env`. For a local Kind
battle, `scripts/dev/run-k8s-cli-agent.sh` sets them while an authenticated host
worker is connected:

```bash
./scripts/dev/run-k8s-cli-agent.sh codex
```

The helper supports `auto`, `codex`, `antigravity`, `claude`, `both` and `all`
(`gemini` is a compatibility alias). `both` means Codex plus Antigravity, and
`all` requires all three CLIs. `auto` selects every available authenticated CLI.
Use a saved login and a stable release of Codex `0.177.0` or later,
Antigravity `1.5.0` or later, or Claude Code `2.1.325` or later.
Name a CLI explicitly to see why it was rejected.

The host agent runs `HOST_AGENT_CONCURRENCY` decision slots (default `8`, range
1–8) shared across the enabled CLIs. A model-vs-model battle needs two at once, so
eight covers the engine's four concurrent battles. Set the database CLI limit to
the same number ([limits and the stop switch](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/access.md#limits-and-the-stop-switch)
explains why):

```bash
./scripts/dev/ai-policy.sh cli-slots 8
./scripts/dev/run-k8s-cli-agent.sh auto
```

To reduce load, run fewer slots, for example `HOST_AGENT_CONCURRENCY=2`, and set
`cli-slots 2` to match.

The helper checks the CLI version policy and the existing host login, forwards
only the internal AI gateway service to loopback, runs the decision agent on the
host, and makes selectable through the API, while it runs, only the profiles the
agent's `/status` reports it serves. It prints each profile the agent dropped with
the agent's reason. A CLI that updated itself after the helper checked its version
fails the agent's own check, so the helper then re-pins the installed versions and
restarts the agent once; it exits if the agent serves none of the selected CLIs.
No CLI login directory or provider credential is mounted into the cluster. Keep it
running for the whole battle and press Ctrl+C afterwards. The host agent passes the
[selected model](../architecture/ai-decisions.md#model-selection-and-latency)
to the CLI with `--model`. Install and sign in with [Claude setup](claude-cli.md) and
[Antigravity setup](antigravity-cli.md). Do not reuse these
credentials outside the disposable local cluster.

## Deploy a revision

```bash
./scripts/dev/deploy-local.sh
```

The script deploys the checkout it is in. It stops at the first stage that fails:

1. Check `.env`, the identity of the registered cluster and its gateway controller.
2. Build both images, uncommitted changes included, tag them with the full SHA of the
   checked-out commit, and load them into Kind.
3. Apply the Secrets from `.env` and [`infra/local/cluster`](../../infra/local/cluster):
   namespace, settings, PostgreSQL and the HTTP gateway.
4. Run the [migration job](#migration-gate). If it fails, the application is not changed.
5. Apply the application, restart its pods so that they read the Secrets and settings,
   and wait for each rollout.
6. Run [`check-local.sh`](#open-and-verify-the-application).

Set `ROLLOUT_TIMEOUT`, for example `600s`, to wait longer for each rollout on a slow
connection. To deploy another commit, check it out first.

### Build only the images

```bash
./scripts/ci/build-images.sh
# With the build number that a CI build would have:
CI_BUILD_NUMBER=27 ./scripts/ci/build-images.sh
```

On its own, the build refuses a dirty worktree, because a Git SHA cannot identify
uncommitted source. `ALLOW_DIRTY=1` turns that off for a local experiment; do not
publish an image produced that way. Image names, `VERSION` and build-number aliases are
described in [image identity and releases](releases.md#versions-and-image-names).

## Inspect each stage

The following sections show individual stages for diagnosis. Direct `kubectl`
commands do not use the registration, so select its kubeconfig in a dedicated shell
before running the inspection or cleanup commands:

```bash
export KUBECONFIG="$HOME/.config/autonomous-battlefield/dev/kubeconfig"
kubectl config current-context  # must be battlefield-dev
```

### PostgreSQL and configuration

```bash
kubectl rollout status statefulset/battlefield-postgres \
  --namespace battlefield \
  --timeout=120s
```

The local PostgreSQL StatefulSet uses a 1 GiB persistent volume from `kind`'s
default local-path provisioner. It is suitable for learning only.

### Migration gate

The migration Job runs the server with `-migrate` and requires the
`battlefield-auth` Secret because startup still validates API configuration.
Deployment supplies the same dev/production environment as the API; CLI profiles
are disabled in this Job.

The deployment script deletes the previous completed Job, recreates it with the
selected backend image, and waits for success. Inspect the result with:

```bash
kubectl wait --for=condition=complete \
  job/battlefield-migrate \
  --namespace battlefield \
  --timeout=120s

kubectl logs job/battlefield-migrate --namespace battlefield
```

Do not apply the application stage if the Job fails.

### Application

```bash
kubectl rollout status deployment/battlefield-api \
  --namespace battlefield \
  --timeout=120s
kubectl rollout status deployment/battlefield-engine \
  --namespace battlefield \
  --timeout=120s
kubectl rollout status deployment/battlefield-agent \
  --namespace battlefield \
  --timeout=120s
kubectl rollout status deployment/battlefield-ai-gateway \
  --namespace battlefield \
  --timeout=120s
kubectl rollout status deployment/battlefield-frontend \
  --namespace battlefield \
  --timeout=120s

kubectl get pods,services,jobs,persistentvolumeclaims \
  --namespace battlefield
```

The base application retains a portable Ingress for later cloud overlays. The
Kind overlay removes that unhandled resource and uses Gateway API routes
managed by Envoy Gateway instead. The API HPA remains a scaling exercise; its
CPU target is `<unknown>` until metrics-server is installed.

### Observability

`deploy-local.sh` leaves monitoring as it is. Install and inspect it from
`ordinalfrontier-infra`, which reads the same registration: see
[Run the local stack](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/observability.md#run-the-local-stack).

## Open and verify the application

Open `http://battlefield.localhost:8888`. The Gateway API routes `/v1` directly
to the API and all other paths to the frontend. The `.localhost` domain resolves
to loopback without an `/etc/hosts` entry. The frontend Nginx process retains
its internal `/v1` proxy so direct Service access and cloud deployment overlays
continue to work.

Check the running game at any time:

```bash
./scripts/dev/check-local.sh
```

It waits for the pods, loads the page, signs in as the administrator and makes an API
request that reads the database, all through the gateway. The login comes from the
cluster's `battlefield-auth` Secret and is not printed.

## Diagnose a local deployment

Start with workload state, recent events, and the application logs:

```bash
kubectl get deployments,pods,services,endpointslices \
  --namespace battlefield \
  --output wide
kubectl get events --namespace battlefield \
  --sort-by='.metadata.creationTimestamp'
kubectl logs deployment/battlefield-api \
  --namespace battlefield --tail=100
kubectl logs deployment/battlefield-engine \
  --namespace battlefield --tail=100
kubectl logs deployment/battlefield-agent \
  --namespace battlefield --tail=100
kubectl logs deployment/battlefield-ai-gateway \
  --namespace battlefield --tail=100
kubectl logs deployment/battlefield-frontend \
  --namespace battlefield --tail=100
```

Use `kubectl describe pod <pod-name> --namespace battlefield` for probe,
scheduling, image, or volume failures. A completed migration pod is expected;
inspect `job/battlefield-migrate` only when its Job did not reach `Complete`.

## Remove the local deployment

Deleting both local namespaces also deletes the PostgreSQL claim, observability
data, and logging collector. Remove Prometheus's cluster-scoped kubelet access
at the same time:

```bash
kubectl delete clusterrole/battlefield-prometheus-kubelet \
  clusterrolebinding/battlefield-prometheus-kubelet \
  --ignore-not-found
kubectl delete namespace battlefield battlefield-logging
```

Deleting the entire `kind` cluster has the same data-loss consequence.
