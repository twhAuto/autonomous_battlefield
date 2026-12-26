# Observability operations

Use this guide to deploy and inspect metrics, traces and logs, and configure
production monitoring trust. The [observability architecture](../architecture/observability.md)
owns signal paths, metric and log contracts, trace relationships and proposed SLOs.

## Run the local stack

After [dev environment registration and secret preparation](../developer/local-setup.md#wsl-setup-and-normal-use),
build and deploy the complete stack with:

```bash
DEPLOY_COMPONENTS=all SMOKE_TEST_OBSERVABILITY=1 ./scripts/dev/deploy-local.sh
```

Visit `http://grafana.localhost:8888` and open **Autonomous Battlefield /
Autonomous Battlefield Overview** for application SLIs, **Autonomous
Battlefield / Kubernetes Workloads** for pod state and resource usage, or
**Autonomous Battlefield / Battle Traces** to follow one battle's traces. The
anonymous local user is a Viewer, which Grafana does not allow into Explore; the
Battle Traces dashboard lists a battle's engine and decision traces and draws the
selected trace, so no Editor access is needed. Visit
`http://kibana.localhost:8888`, open **Discover**, and select **Autonomous
Battlefield Logs** for logs. The deployment job creates that data view before
the observability stage is considered complete.

For model-controller troubleshooting, open the provisioned **Battlefield AI
Decisions** saved search in Discover. It filters to decision lifecycle events
and defaults to `@timestamp` and readable `msg` columns. Expand a row to see
the correlation fields needed to follow one decision across the
engine, AI gateway, and in-cluster agent: `battle_id`, `request_id`,
`faction_id`, `target_tick`, `profile_id`, `decision_status`,
`error_category`, `fallback_source`, and `duration_ms`. The collector includes
the API, engine, agent, AI gateway, frontend, and migration workloads. A
subscription CLI worker runs outside Kubernetes (the development bridge terminal,
or the CLI VM's `battlefield-worker` journal in production), so its process-local
messages stay there; its claims, MCP tool calls, submissions, failures and final
engine resolution are recorded by Kubernetes services and appear in Kibana.

For a compact timeline, select `@timestamp` and `msg`; expand rows for structured
correlation fields. Use DEBUG only while diagnosing tick or health-request details,
then restore INFO and restart the process. Paste a log's `trace_id` into the
**Trace ID** box of the Battle Traces dashboard; sampling can leave a logged trace
without stored span data. See [structured logs](../architecture/observability.md#structured-logs)
for event semantics and excluded sensitive fields.

Useful KQL filters include:

```text
event: decision_*
decision_status: fallback
error_category: timeout
battle_id: "<battle UUID>"
request_id: "<decision UUID>"
```

Local Grafana allows anonymous Viewer access and disables basic login. The
local Elasticsearch and Kibana deployment also disables authentication. Envoy
Gateway exposes the web interfaces only through a Kind node port bound to
`127.0.0.1`, so they are reachable from the local machine but not the network.

For the direct `kubectl` commands below, first select the registered dev
kubeconfig in this shell:

```bash
export KUBECONFIG="$HOME/.config/autonomous-battlefield/dev/kubeconfig"
kubectl config current-context  # must be battlefield-dev
```

As a troubleshooting fallback, bypass the gateway with a temporary forward:

```bash
kubectl port-forward --namespace battlefield \
  service/battlefield-grafana 3000:3000
```

Inspect Prometheus targets, rules, and queries:

```bash
kubectl port-forward --namespace battlefield \
  service/battlefield-prometheus 9090:9090
```

Open `http://localhost:9090/targets` or `http://localhost:9090/rules`. Useful
starter queries are:

```promql
battlefield:api_availability:ratio_rate5m

histogram_quantile(
  0.95,
  sum by (le, route) (
    rate(battlefield_http_server_request_duration_seconds_bucket{component="api"}[5m])
  )
)

sum by (outcome) (
  increase(battlefield_engine_battles_processed_total{component="engine"}[1h])
)

sum by (phase) (
  kube_pod_status_phase{namespace="battlefield"} == 1
)

sum by (pod) (
  rate(container_cpu_usage_seconds_total{
    namespace="battlefield", container!="", container!="POD"
  }[5m])
)

sum by (pod) (
  container_memory_working_set_bytes{
    namespace="battlefield", container!="", container!="POD"
  }
)
```

Useful Kibana Query Language filters in Discover include:

```text
service: api
service: engine and level: ERROR
kubernetes.container_name: frontend
request_id: "<request-id>"
```

To inspect Elasticsearch directly:

```bash
kubectl port-forward --namespace battlefield \
  service/battlefield-elasticsearch 9200:9200
curl --fail 'http://localhost:9200/_cat/indices/battlefield-app-*?v'
```

For a direct endpoint check:

```bash
kubectl port-forward --namespace battlefield \
  service/battlefield-api 8080:8080
curl --fail http://localhost:8080/metrics
```

## Storage and access by environment

Development Kind and production K3s run the same stack; the
[architecture environments table](../architecture/observability.md#environments)
summarizes the differences and the accepted access risk.

- **Metrics, dashboards and traces:** the Prometheus TSDB, Grafana database and
  Tempo storage use `emptyDir` in both environments, so their data is lost when a
  pod is replaced, which a changed image or settings file also causes. Prometheus
  keeps up to 30 days only while its pod remains intact.
- **Logs and Kibana objects:** Elasticsearch indices and Kibana saved objects use
  the `battlefield-elasticsearch-data` PVC: 10 Gi on Kind's `standard` class, and
  20 Gi on [`battlefield-retained`](k3s-delivery.md#deliver-and-verify) in production,
  which survives pod and guest-OS
  replacement. Neither is a backup against cluster or disk loss. The setup Job
  recreates checked-in saved objects but does not restore logs.
- **Access:** on Kind, use `grafana.localhost` and `kibana.localhost` through the
  loopback gateway. In production, use `grafana.home.arpa` and `kibana.home.arpa`
  from the host network; the [local HTTPS workflow](local-https-platform.md) owns
  those routes. Neither is published through the Cloudflare tunnel.

Elasticsearch keeps its container root filesystem read-only. A non-root init
container copies the image's complete default configuration and the checked-in
`elasticsearch.yml` into a dedicated writable `emptyDir`, because Elasticsearch
must create and upgrade `elasticsearch.keystore` in that directory at startup.
The writable mount contains configuration state only and remains disposable.

For AWS, keep the application metric contract but replace the local stack with
a durable managed or self-hosted metrics and logging backend. Add ingress or
load-balancer metrics so the availability SLI covers failures that never reach
the API, retain Kubernetes workload and container metrics with an EKS-compatible
collector, use durable retention and lifecycle policies, encrypt log transport
and storage, configure authenticated least-privilege Grafana and Kibana access,
and route alerts to an owned notification channel. The unauthenticated Elastic
and anonymous Grafana configuration is accepted only for the private,
single-operator K3s cluster; do not reuse it on a shared cluster or one reachable
from untrusted networks.

## Change production monitoring

Production monitoring has its own reviewed job, `battlefield-platform/observability`.
[Application delivery](jenkins.md#production-delivery) never changes monitoring; it ends
with the same check as the job's `verify`. The job applies the monitoring manifests of
`main`, the application's alerts and dashboards among them. The gateway routes and
network rules belong to application delivery, so on a new cluster deliver the
application first.

Open the job and choose **Build with Parameters**:

- **verify** (default) changes nothing. It checks targets, metrics, dashboards, logs and
  traces, and compares the cluster with the manifests.
- **plan** changes nothing either. It prints what an apply would create or change, the
  programs it would restart, whose stored metrics or traces that clears, and each
  version. `observability-plan.diff` holds the exact differences.
- **apply** makes a fresh plan, waits up to ten minutes for the registered approver,
  applies the plan and runs the check. It refuses the plan when the cluster or `main`
  changed during the review.

A completed apply records its revision and a checksum of the manifests in the
`battlefield-observability-release` ConfigMap. `verify` reads that record:

| `verify` finds | Result | Next step |
| --- | --- | --- |
| No record, or a record of other manifests than those of `main` | Notice: an apply is waiting | Run **apply** when it suits you |
| A program that is not ready, or a failed check | Problem | Read the check's output, correct the cause in `main` or the cluster, then run **apply** |
| The recorded manifests, but a cluster that differs from them | Problem: somebody changed it outside the job | Run **apply** to restore the manifests |

A problem fails `verify` and marks a delivery unstable. Neither job rolls monitoring
back: an apply that fails leaves the record alone, and a new apply after the correction
completes it. The comparison covers what the manifests contain: something that was
added by hand is neither reported nor removed, and an object deleted from the
manifests stays until you delete it in the cluster.

To change a version, change the image tag and digest in
`infra/deploy/base/observability` or `infra/deploy/base/logging-collector`, release it to
`main` and run **apply**. Elasticsearch and Kibana need the same version, and
Elasticsearch cannot open data that a newer version stored; a plan that breaks either
rule is refused. Before an Elasticsearch upgrade, read its release notes, because the
only way back is an empty store.

From a clean checkout of `origin/main` on the host, the registered operator can run the
same operation without Jenkins:

```bash
python3 scripts/infra/observability.py verify --report /tmp/observability-verify.json
```

`plan` and `apply` also take `--revision` with the full commit, and `--receipt` with a
private path outside the checkout that both share.

## Elasticsearch and Kibana recovery

Pod replacement preserves the Elasticsearch and Kibana state described in
[storage and access](#storage-and-access-by-environment). Storage loss or cluster
recreation requires recovery; export or snapshot data before transferring storage
and follow the target's recovery procedure.

The deployment helper waits for Elasticsearch and the other observability
workloads, then compares Kibana with the store it runs on and with its setup job.
When a setup completes, the helper records the ID of the Elasticsearch store and a
checksum of the setup job in the `autonomous-battlefield.dev/kibana-setup`
annotation on the Kibana Deployment.

| The helper finds | It |
| --- | --- |
| A matching record and the checked-in saved objects | Leaves Kibana, its setup job and its saved objects alone |
| A changed setup job or a deleted saved object | Runs the setup job |
| Another store, or no record (first install, or a setup that failed) | Restarts Kibana, then runs the setup job |

Kibana creates its indices only at startup. On a replaced store it can report itself
healthy and still refuse every change until it restarts. The setup job overwrites the
checked-in saved objects, so edits made to them in Kibana last until its next run.

Applying the observability Kustomization alone does not create the setup job. The job
has a 300-second deadline, bounded HTTP requests, and separate pods for retries so
failed-attempt logs remain available. The helper detects both successful and failed
Job conditions and prints job, pod, and container diagnostics on failure. Finished
jobs are retained for 300 seconds.

To repair Kibana, remove the record and repeat the observability rollout, which then
restarts Kibana and runs its setup:

```bash
kubectl -n battlefield annotate deployment/battlefield-kibana \
  autonomous-battlefield.dev/kibana-setup-
```

On Kind, run `DEPLOY_COMPONENTS=observability ./scripts/dev/deploy-local.sh`. In
production, [apply monitoring](#change-production-monitoring).

## Find a battle trace

Open **Autonomous Battlefield / Battle Traces** and enter a **Battle ID** to list
its engine and decision traces, or a **Trace ID** to draw one trace. The anonymous
Viewer cannot open Grafana Explore and the login form is disabled, so the TraceQL
queries below apply only where Grafana has been configured with Editor access; the
dashboard panels cover the same searches. Links point from the later trace to the earlier one:
the engine trace links to the creating request, and each decision links to its
decision window. To follow a battle end to end in TraceQL:

- `{ span."battlefield.battle_id" = "<battle ID>" }` finds the engine trace; its
  root's link opens the creating request.
- `{ span."langfuse.trace.metadata.battle_id" = "<battle ID>" }` lists the
  decision traces; each root's link opens its decision window in the engine trace.

Tempo's search results can omit leading zeros from trace IDs; pad them to 32 hex
characters before comparing them with link targets.

## Verify application metrics

HTTP request series appear only after a replica handles application traffic;
lifecycle probes and metrics scrapes bypass request instrumentation. The smoke
test probes `/v1/auth/session` through the same port-forward used for the metrics
scrape, accepting anonymous session responses of 200 or 401, then waits for the
request counter. Gateway traffic may reach another replica.

## AI decision traces in Langfuse

Open `http://langfuse.localhost:8888` through the shared gateway after installation.
The installed project is detected automatically by observability deployments and
host CLI launches; neither a UI port-forward nor a per-shell tracing flag is needed.

The optional self-hosted [Langfuse deployment](langfuse.md) adds decision, model,
and tool observations to the existing collector. AI spans are sampled at 100%;
infrastructure retains its configured sampling ratio and Tempo pipeline. Codex
JSONL and Antigravity envelopes provide explicitly scoped CLI usage totals.
The decision inspector shows known cache/reasoning counts and a trace link for
new recorded decisions. Raw prompts, tool payloads and reasoning are excluded.
See the linked guide for installation, host CLI forwarding and measurement limits.

## Production kubelet TLS

Production Prometheus does not use the development-only
`insecure_skip_verify: true` cAdvisor setting. Its staged overlay requires
`BF_KUBELET_CA_FILE` in the private production `deployment.env`; relative paths
resolve beside that file. The bundle is mounted at `/etc/prometheus/kubelet-ca.crt`
through the generated Prometheus ConfigMap. Normal CA and node-IP SAN verification
remain enabled; missing or invalid trust stops staging before workload changes.
Prometheus keeps only `nodes/metrics` permission, never broad `nodes/proxy` access.

For K3s, the platform job exports the cluster's serving CA and
[K3s registration](k3s-delivery.md#prepare-a-separate-registration) copies it into the
profile as `kubelet-ca.crt`. Only the retained Kind recovery profile needs the
Kind path: collect the current public serving certificates through the trusted
Docker daemon, after environment and cluster UID validation:

```bash
./scripts/ops/export-kind-kubelet-ca.sh
```

The helper reads only `/var/lib/kubelet/pki/kubelet.crt` from the registered Kind
nodes, rejects private keys and certificates expiring within seven days, and writes
`kubelet-ca.crt` beside production `deployment.env`. Add:

```dotenv
BF_KUBELET_CA_FILE=kubelet-ca.crt
```

Review the exported certificates and ensure they cover the node IPs used by
Prometheus discovery. For a cluster with CA-issued kubelet certificates, provision
that approved CA bundle instead. Do not copy a certificate from an unauthenticated
network handshake or use the public system root bundle as a production default.
After adding nodes or rotating serving certificates, refresh the approved bundle
and [apply monitoring](#change-production-monitoring). A trust failure is a deployment
failure, not a reason to disable certificate verification.

API scrape verification checks every nonterminating API pod against its
actual IP and current readiness, the deployment generation and desired replica
count, and a successful scrape within 60 seconds. Missing discovery, a failed
replica, stale results, or incomplete HPA rollout cannot pass on another pod's
healthy metric. The bounded 120-second wait still accommodates discovery after
rollout and returns immediately when every expected target is healthy.

## Load tests and failure drills

Run these procedures on demand against a separately registered disposable dev Kind
cluster. Production is forbidden for the failure drills. Record the date, exact
revision, environment, load, recovery timings and artifact locations in the
relevant Notion task or evidence page. Measurements from one host do not establish
current production capacity. The [observability architecture](../architecture/observability.md#proposed-slis-and-slos)
defines the proposed objectives; inspect the metrics in this guide while testing.

```bash
# Representative load: 20 viewers for 10 minutes against two scripted battles.
# Set the load explicitly; run-k6.sh otherwise applies its 3-viewer, 30 s smoke defaults.
ADMIN_USERNAME=... ADMIN_PASSWORD=... DEPLOY_ENV=dev K6_VUS=20 K6_DURATION=10m \
  ./scripts/perf/run-k6.sh backend/test/performance/k6-representative.js

# Saturation: K6_STAGES replaces the fixed viewer count and duration.
ADMIN_USERNAME=... ADMIN_PASSWORD=... DEPLOY_ENV=dev \
  K6_STAGES=30s:100,60s:100,30s:300,60s:300,30s:600,60s:600,20s:0 \
  ./scripts/perf/run-k6.sh backend/test/performance/k6-representative.js

# Failure drills: requires BF_DISPOSABLE=1 in the dev profile; restore it afterwards.
DEPLOY_ENV=dev RUN_DESTRUCTIVE_KIND_DRILLS=I_UNDERSTAND_THIS_RESTARTS_DISPOSABLE_KIND_WORKLOADS \
  ./scripts/dev/run-kind-failure-drills.sh
```

For an AI outage, set `runtime_policy.ai_enabled` to `false` in the dev
database, run a battle with one model controller, and restore it to `true`.
New model decisions are stored as `failed` with `ai_disabled_or_budget` and are
never claimed, so no provider is called even for an API profile.

`backend/test/performance/k6-representative.js` queues the admitted number of
scripted battles (two per person) and replays the battle page: each viewer
polls status, the next event page, and decision history once a second, and
browses history once the battle settles. It records two battle metrics from
server timestamps: `battle_queue_wait_seconds` (queued to started) and
`battle_pace_ratio` (run time divided by ticks; 1.0 is one tick per second).
`battles_completed` must be 100%, so one failed or unfinished battle fails the
run even when thousands of polling checks pass.
Run the drills while the representative load runs, so the drill shows its
effect on viewers and on a live battle.

The drill script deletes each workload's pods and fails unless replacement pods
with new UIDs become Ready, so a selector that matches nothing cannot report a
passed drill. Its `artifacts/failure-drills/summary.json` records the recovery
seconds for each drill.

The AI gateway outage drill (`ai-gateway-outage`; set its length with
`AI_GATEWAY_OUTAGE_SECONDS`) restores the deployment to exactly one replica; it does
not capture or restore a different starting count. Use a one-replica AI gateway in the
registered disposable dev environment, and verify its replica count after the drill.

## Decision latency measurements

The battle decision inspector shows total wait and expandable queue, context,
resolution, process-launch and worker-completion timing. The existing **Battle
Traces** dashboard adds **Decision latency by model and effort**, selecting
`battlefield.decision.resolved` spans for the chosen battle. Attributes include
`battlefield.total_wait_ms`, `battlefield.queue_wait_ms`,
`battlefield.claim_to_context_ms`, `battlefield.claim_to_resolution_ms`, model,
effort and resolution status. The generation span records
`battlefield.cli_process_start_ms` (OS launch only); the agent span carries queue
wait and the requested model/effort. These are trace attributes, not unbounded
Prometheus labels. Compare accepted decisions separately from fallback/failure.

Total wait ends at plan acceptance or fallback/failure. Completion is the gateway's
receipt of the worker report, so it includes reporting transport time. Context
latency includes startup and tool/provider round trips and cannot isolate private
model reasoning. Historical absent measurements stay unknown. Reclaimed leases
use the latest claim for execution breakdown and the original request for total
wait. No live speed improvement is established by these measurements alone.
