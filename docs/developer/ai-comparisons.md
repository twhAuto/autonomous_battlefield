# AI controller comparisons

`aieval -mode compare` runs matched, repeated decisions for different controller
variants through the production runner, a loopback AI gateway tool server and the
submission validator, then reports how each variant behaved. This guide covers
running comparisons and reading their reports. The
[decision contracts](../architecture/ai-decisions.md)
own the prompt, memory, knowledge and context behavior being compared.

## Before comparing

The embedded prompt templates live in `backend/internal/ai/prompts/`; each purpose
has one current file, with older revisions kept in Git, and `prompts.go` computes
the version and digest that reports record. Rebuild backend binaries after editing
templates, and restart host agents so recorded prompt digests match the deployed
policy. CLI tools may add their own internal instructions.

To inspect a single decision in a running or saved battle, use the battle
inspector's decision history and saved context; see the
[frontend guide](frontend-guide.md#inspector-and-historical-context).

## Free verification

From `backend/`:

```bash
go run ./cmd/aieval -mode compare \
  -comparison-config evals/comparison.yaml \
  -cases evals/comparison-cases \
  -corpus-version 2026-09-06.comparison-v1 \
  -repetitions 3 -max-steps 4 -max-tokens 1024 -timeout 30s \
  -json ../artifacts/ai-eval/comparison.json
```

The checked-in configuration compares a scripted baseline, a variant without
memory, and a variant without knowledge. All three traverse the production API
runner, loopback AI gateway tool server, and submission validator. This is a free
integration check, not evidence that memory improves a real model's strategy.

From the repository root, `./scripts/test/test-ai-evals.sh` runs the cases in
`backend/evals/cases` as CI does. A scripted model plays each case through the same
runner, tool server and validator. A case that names a `refusal` passes only if the
tool server or validator gave that answer; its `directCalls` reach the tool server
after the runner has stopped. Both checks keep decisions in memory, so the
integration tests in `backend/internal/battle/repo` cover the rules that PostgreSQL
enforces.

## Live comparisons

Create a separate variant configuration, for example:

```yaml
variants:
  - id: gpt
    provider: openai
    model: YOUR_REVIEWED_API_MODEL
  - id: claude
    provider: anthropic
    model: YOUR_REVIEWED_API_MODEL
    reasoningEffort: medium
    prefetchContext: true
  - id: codex
    provider: codex-cli
    model: YOUR_INSTALLED_CODEX_MODEL
  - id: antigravity
    provider: antigravity-cli
    model: YOUR_INSTALLED_ANTIGRAVITY_MODEL
```

Supported providers are `scripted`, the APIs `openai`, `gemini` and `anthropic`, and
`codex-cli`, `antigravity-cli` and `claude-cli`. Use explicit model identifiers. API models
must appear in the reviewed `evals/pricing.yaml` snapshot, and the key must be in
`OPENAI_API_KEY`, `GEMINI_API_KEY` or `ANTHROPIC_API_KEY`. CLI variants use the existing host
login and the production runner's isolation.

Live execution requires `AI_EVAL_ALLOW_LIVE=1`; API variants additionally require
`AI_EVAL_ALLOW_PAID=1`. Invoke the same command with your configuration file.
Do not put credentials into YAML or reports.

For a context-delivery comparison, use two variants with the same provider, `model` and
`reasoningEffort` (for example `low`), and set `prefetchContext: true` on only one. Omitted prefetch is false, although battle profiles prefetch by default, so set it on
API variants to evaluate them as battles run them. Antigravity always prefetches and takes no
effort. The runner validates reasoning effort against the provider's supported values; without
one, the model's default applies. Scripted variants reject both options. Keep the
corpus and memory/knowledge settings identical. Reports record both options, and
`durationMs` includes prefetch, CLI startup and completion; it is not the battle's
claim-to-resolution interval. See the [cluster comparison procedure](#context-prefetch-in-real-battles)
for measurements from real battles.

Comparisons accept at most 20 cases, 8 variants, and 10 repetitions, with a
per-sample timeout of at most five minutes. API turns and output tokens use the
specified limits. Reasoning counts as output, so a limit below the `maxOutputTokens` of the
battle profile in [`config.yaml`](../../backend/config.yaml) can end a turn before its tool
call. One `-max-tokens` applies to every API variant: to evaluate profiles with different
limits as battles run them, compare each in its own run. CLI subprocesses have the per-sample deadline and submission
rejection limit, but their internal turns/tokens are not controlled by these
API flags. Reports state this difference; do not describe such a comparison as
having identical token budgets. CLI subscription usage has no API cost estimate.

## Context prefetch in real battles

The comparison above runs frozen synthetic contexts without changing a cluster. To compare
[prefetched and tool-fetched context](../architecture/ai-decisions.md#context-prefetch) in
battles, start the tool-fetch baseline on the registered test cluster with
`HOST_CLI_PREFETCH_CONTEXT=false ./scripts/dev/run-k8s-cli-agent.sh codex` (or `claude`);
`true` or an omitted variable gives prefetch. The launcher writes the value to the selected
Codex or Claude profile as `prefetchContext`. Do not run baseline and prefetch workers
against the same profile concurrently: finish current battles and drain the worker before
switching modes, and restart it without the override afterwards.

Run short battles using identical scenario, factions, timing, model, effort and
concurrency. Compare accepted-plan median/p95, failure/fallback count and tokens;
record the code/prompt revision and `contextDelivery`. The context interval ends
before CLI startup in prefetch mode and cannot by itself establish a speedup.
Record serialized bytes separately from model tokens, and reported cached input
separately from uncached input; a longer identical prefix alone does not establish a cache
hit. API and tool-fetch CLI paths put a request ID before the context tool result.

Compaction (`tables-v1`) applies whenever an encoding is smaller, in both delivery modes. No
profile, session or environment setting turns it off, so compare code revisions against the
same frozen observations to evaluate a change to it. Offline byte savings do not establish
token savings or model decision quality.

## Memory and knowledge ablations

Set `withoutMemory: true` on a variant for a controlled memory ablation, and
`withoutKnowledge: true` to drop retrieved knowledge and the optional card guidance
in the unit reference, independently of each other and without changing the
baseline. The comparison YAML accepts the same top-level `knowledgeRetrieval`
block as the engine, and a case can set `knowledgeRuleset` to prepare its context
with the production selector. The large-roster fixture in `evals/comparison-cases/`
contains 23 units, exercising selection without changing the production roster.
Run the same corpus with different configuration files to compare budgets.

Memory observations precede their associated plans; they do not measure the plans'
effects. Historical names and rationales are untrusted data, and current legal
choices take precedence. A `faction_memory_unavailable` log means the optional
history read failed and the decision proceeded without memory.

## Reading reports

Schema `battlefield.ai-comparison.v1` records the prompt digest, corpus version,
variant/provider/model/runtime, memory mode, budgets, repetition, context hash,
validation failures, acceptance, latency, reported usage/cost, and tactical plan
fingerprints. Names, rationales, and request metadata do not affect tactical
diversity. Raw observations, prompts, capabilities, provider output and full
knowledge text are excluded; retrieval metadata is included. Submission attempts
are recorded in each sample's `toolCalls`.

Each case also records `contextBytes` and `unitDetailCalls`; aggregates include
`totalInputTokens`, `unitDetailCalls` and `lookupRate` (the fraction of cases that
fetched unit details), and provider-versus-scripted comparisons include input-token
and lookup-rate deltas. Scripted token counts are fixture values, not measured
provider savings. Each case keeps the runner's `usage` object: its scope, reported
input/output, optional cached/reasoning subsets, model-call count and
CLI-invocation count. A missing optional counter means unavailable, not zero. CLI
totals aggregate the CLI session, while API counts sum reported model attempts;
neither is an initial-context token count.

Each sample uses a fresh runner and isolated decision repository. Cases and
repetitions are matched across variants; execution order rotates by repetition.
The harness checks the repository for acceptance, so a successful CLI exit
without a valid submission fails. A failed sample is retained in JSON and makes
the command exit unsuccessfully. Comparison mode produces JSON; the existing
`deterministic` and `provider` modes retain their JSON/JUnit reports.

Compare context hashes and rules versions when matching reports. Archive each
report with the source revision to compare prompt revisions across builds.
Different memory modes intentionally have different context hashes.

Acceptance and invalid-plan rates measure contract correctness, not battlefield
strength. Win rate is null because this harness evaluates individual decisions,
not complete matches. Use full battle outcomes in `battle_controller_evaluation`
for win rates; do not interpret a successful decision as a win. Zero aggregate
estimated cost can mean missing pricing/CLI usage, not a free live run. Cached input is
charged at its own price when `pricing.yaml` has one. The usage does not count input written
to the cache apart, so the estimate is too low wherever a provider charges more for those
writes. Use
[Langfuse](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/langfuse.md) for production model and tool timing.

## Related checks

From `backend/`:

```bash
go test ./internal/ai/agentview -run TestCompactContextSizeByBattleStage -v
```

checks that the synthetic opening, midgame and large contexts keep identical
battlefield data while the compact encodings do not grow the initial response.
The opt-in real-CLI transport checks (`BATTLEFIELD_LIVE_AGY`, `BATTLEFIELD_LIVE_CODEX`,
`BATTLEFIELD_LIVE_CLAUDE`) use only synthetic data and the existing subscription
login; see the [Antigravity](antigravity-cli.md) and
[Claude](claude-cli.md) guides. Run the
[coverage gates](ci.md#coverage-gate-details) before declaring a change complete.

For Codex, run from `backend/` (uses subscription allowance):

```bash
PATH="$HOME/.local/bin:$PATH" BATTLEFIELD_LIVE_CODEX=1 go test ./internal/ai/mcpserver -run '^TestCodexLiveDecision$' -count=1 -v
```
