---
name: triage-ci
description: Diagnose and fix Autonomous Battlefield Jenkins PR or main pipeline failures. Use for "why did CI fail", "fix the Jenkins build", or a failed lint, coverage, security, build, or deployment gate.
---

# Triage CI

1. Read `docs/developer/ci.md`, the [Jenkins guide of `ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md), and the failing run's exact branch, commit, PR target, stages, console output, and published checks. Identify both the PR head and target commit tested by the run, using the checkout or synthetic merge parents when applicable. Compare that pair with the current PR head and target tip before treating a prior green build as current evidence. A queued, aborted, or skipped stage is not a passing check. Jenkins PR verification only runs for targets `dev` or `main`; work-branch stack targets are skipped and require a build after retargeting to `dev`.
2. Find the earliest actionable failure and classify it using evidence: code/test regression, threshold or scanner finding, agent/tool/credential problem, external service outage, or pipeline configuration. Inspect downstream failures for shared causes before choosing a fix. Never change coverage thresholds or lint limits, or suppress findings.
3. Reproduce the smallest applicable check through the existing `scripts/test/` and `scripts/ci/` entry points; use `with-test-postgres.sh` for backend coverage and `test-deployment.sh` for deployment changes. If `test/boundaries` fails, a forbidden dependency means fixing the import, not the rule (change a rule only with user approval); a stale component map means regenerating `docs/developer/component-map.md` with the command in its failure message.
4. Fix the cause when within the task's scope. Rerun affected checks and inspect a new Jenkins result when available. If the failure is environmental, document the failing dependency, evidence, owner/action, and whether a safe retry is warranted; do not disguise it as a source fix.
5. Report the failing run and head, first actionable error, diagnosis, change made, commands/results, and checks still pending or blocked. Do not equate a local reproduction with a green Jenkins gate.
