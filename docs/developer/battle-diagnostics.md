# Battle diagnostics and load tests

Use this guide to follow one battle through the system, measure how long decisions take,
and test the application under load and failure. Grafana and the other monitoring services
are installed from [`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/observability.md#run-the-local-stack),
whose runbook covers dashboards, logs and their storage. The
[observability architecture](../architecture/observability.md) explains the signals.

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

## Decision latency measurements

The battle decision inspector shows total wait and expandable queue, context,
resolution, process-launch and worker-completion timing. The **Battle
Traces** dashboard has **Decision latency by model and effort**, selecting
`battlefield.decision.resolved` spans for the chosen battle. Attributes include
`battlefield.total_wait_ms`, `battlefield.queue_wait_ms`,
`battlefield.claim_to_context_ms`, `battlefield.claim_to_resolution_ms`, model,
effort and resolution status. The generation span records
`battlefield.cli_process_start_ms` (OS launch only); the agent span carries queue
wait and the requested model/effort. These are trace attributes, not unbounded
Prometheus labels. Compare accepted decisions separately from fallback/failure.

Total wait ends at plan acceptance or fallback/failure. Completion is the gateway's
receipt of the worker report, so it includes reporting transport time. What context
latency covers depends on [how the context is delivered](../architecture/ai-decisions.md#context-prefetch).
Historical absent measurements stay unknown. Reclaimed leases
use the latest claim for execution breakdown and the original request for total
wait. No live speed improvement is established by these measurements alone.

## Load tests

Run load tests and failure drills on demand against a separately registered disposable
dev Kind cluster. Production is forbidden for the failure drills. Record the date, exact
revision, environment, load, recovery timings and artifact locations in the
relevant Notion task or evidence page. Measurements from one host do not establish
current production capacity. The [observability architecture](../architecture/observability.md#proposed-slis-and-slos)
defines the proposed objectives; watch its metrics while testing.

Select that cluster's registration in every terminal you use for these commands. Without
it, the scripts act on the default local cluster.

```bash
export BATTLEFIELD_ENV_FILE=/path/to/disposable/deployment.env

# Representative load: 20 viewers for 10 minutes against two scripted battles.
# Set the load explicitly; run-k6.sh otherwise applies its 3-viewer, 30 s smoke defaults.
ADMIN_USERNAME=... ADMIN_PASSWORD=... DEPLOY_ENV=dev K6_VUS=20 K6_DURATION=10m \
  ./scripts/perf/run-k6.sh backend/test/performance/k6-representative.js

# Saturation: K6_STAGES replaces the fixed viewer count and duration.
ADMIN_USERNAME=... ADMIN_PASSWORD=... DEPLOY_ENV=dev \
  K6_STAGES=30s:100,60s:100,30s:300,60s:300,30s:600,60s:600,20s:0 \
  ./scripts/perf/run-k6.sh backend/test/performance/k6-representative.js
```

`backend/test/performance/k6-representative.js` signs in as Admin, whose battles bypass the
[admission limits](../architecture/api.md#admission-limits). It queues two scripted
battles, or `K6_BATTLES`, and replays the battle page: each viewer
polls status, the next event page, and decision history once a second, and
browses history once the battle settles. It records two battle metrics from
server timestamps: `battle_queue_wait_seconds` (queued to started) and
`battle_pace_ratio` (run time divided by ticks; 1.0 is one tick per second).
`battles_completed` must be 100%, so one failed or unfinished battle fails the
run even when thousands of polling checks pass.

## Failure drills

The drills restart the engine and the database and stop the AI gateway for a while. They
refuse a cluster whose registration does not set `BF_DISPOSABLE=1`. Never set it for a
cluster whose data you want to keep.

```bash
export BATTLEFIELD_ENV_FILE=/path/to/disposable/deployment.env
DEPLOY_ENV=dev RUN_DESTRUCTIVE_KIND_DRILLS=I_UNDERSTAND_THIS_RESTARTS_DISPOSABLE_KIND_WORKLOADS \
  ./scripts/dev/run-kind-failure-drills.sh
```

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

For an AI outage, set `runtime_policy.ai_enabled` to `false` in the dev
database, run a battle with one model controller, and restore it to `true`.
New model decisions are stored as `failed` with `ai_disabled_or_budget` and are
never claimed, so no provider is called even for an API profile.
