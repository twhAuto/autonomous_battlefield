# OrdinalFrontier agent guidance

The [rules for every OrdinalFrontier repository](#rules-for-every-ordinalfrontier-repository)
at the end of this file are a copy from `wh-dev-tools`. The sections before them apply to
this repository only.

## Branches and pull requests

- `dev` is the integration branch. Unless the user chooses otherwise, create every
  work branch from a freshly fetched `origin/dev` and open its PR with an explicit
  `--base dev`. Never base new work on `main`.
- Promotion from `dev` to `main` is a separate release action, done only when the
  user requests it. It builds a release and deploys nothing.
- Production is managed from [`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra),
  including deployments, rollbacks and the
  [release pin](https://github.com/twhAuto/ordinalfrontier-infra/blob/main/docs/operations/jenkins.md#release-pin). Do not change production from
  this repository.
- `ordinalfrontier-infra` reads [some files of this repository](docs/developer/codebase-guide.md#layers)
  when it deploys. Before moving or renaming one, prepare the matching change there.
- The checks to run before opening a PR include `./scripts/ci/lint-go.sh` for backend
  changes (gofmt, vet, static analysis, line length and cognitive complexity) and
  `./scripts/test/test-deployment.sh` for deployment changes. Jenkins verifies PRs on the
  shared `battlefield-production` agent by design.
- Besides the shared skills, `.agents/skills/` has one for CI triage and one for
  releases.

## Documentation maintenance

Owning docs:

- Gameplay rules and scenario mechanics: `docs/game/`.
- Runtime components, boundaries, data flows, security, configuration and
  deployment topology: `docs/architecture/system-architecture.md`.
- Model runners, prompts, MCP tools, decision context, plan validation and
  background generation: `docs/architecture/ai-decisions.md`.
- Schema, migrations, database roles, grants and triggers:
  `docs/architecture/database.md`.
- API routes and fields: `docs/architecture/openapi.yaml`. Permissions, errors,
  retries and other API behavior: `docs/architecture/api.md`.
- Source layout, entry points and change paths: `docs/developer/codebase-guide.md`
  and the focused developer guides. `docs/developer/component-map.md` is
  generated; never hand-edit it.
- Building and versioning a release: `docs/developer/releases.md`. Procedures for operating
  production: `docs/operations/` of `ordinalfrontier-infra`.
- Setup, capabilities, ports and documentation entry points: `README.md`.

`python3 scripts/test/test-doc-links.py` checks every internal
Markdown link and heading anchor; `./scripts/test/test-deployment.sh` runs it on
every PR. `TestDocumentedDefaultsMatchLoader` in `backend/internal/config` checks the
settings table in `docs/architecture/system-architecture.md` against the
configuration loader's defaults; a row added to that table needs an entry in the
test.

## Test coverage quality gate

Merge-blocking thresholds: backend Go statement coverage of at least 80% in
aggregate across the module, and each frontend metric (statements, branches,
functions, lines) at least 80%. Add meaningful tests for changed behavior. Do not
lower thresholds, exclude production code, or add coverage-only tests without
explicit user approval.

Before declaring implementation work complete, run the side(s) affected:

```bash
./scripts/test/with-test-postgres.sh ./scripts/test/test-go-coverage.sh
(cd frontend && npm run format:check && npm run lint && npm test -- --coverage)
```

Always measure backend coverage through `with-test-postgres.sh`; without it,
database-backed tests are skipped. If a coverage command cannot run, report that
and do not claim the gate passed. See
[coverage gate details](docs/developer/ci.md#coverage-gate-details) for aggregate
versus per-package figures and harness limits. Documentation- or
infrastructure-only changes use the checks appropriate to those files.

<!-- shared-rules:begin -->
## Rules for every OrdinalFrontier repository

This section is the same in every repository. Change it in
[wh-dev-tools](https://github.com/twhAuto/wh-dev-tools).

### Tickets

Notion is the source of truth for task status. A ticket lives in the backlog of the
repository that its pull request changes:

| Repository | Project page | Backlog database | Ticket ID |
| --- | --- | --- | --- |
| `autonomous_battlefield`, `ordinalfrontier-infra` | **Autonomous Battlefield** | **Autonomous Battlefield Backlog** | `AB-NN` |
| `wh-dev-tools`, `wh-agent-skills` | **Agent Hub** | **Agent Hub Backlog** | `AH-NN` |

The workspace is private: find the page and database by those exact titles with Notion
search. Work that spans both backlogs has a ticket in each, and each links the other under
References; Depends On is only for a ticket that must finish first. Do not copy a backlog
into `README.md`. If Notion MCP is unavailable, continue safe repository work and report
that statuses could not be synchronized.

Every repository change by any agent (Claude, Codex, or another) must be linked to
a Notion ticket. Before the first edit, follow the
[link-ticket skill](https://github.com/twhAuto/wh-agent-skills/blob/main/link-ticket/SKILL.md):
find the matching ticket or create one, and carry its ID in the branch name, every commit
subject, the PR title and the PR Motivation. Never invent an ID; only the user can waive
the requirement for a specific change.

Workflow skills live in `.agents/skills/` (linked from `.claude/skills/`). Use the
matching skill for each task. The shared ones come from
[wh-agent-skills](https://github.com/twhAuto/wh-agent-skills), a submodule in
`.agents/shared-skills`: change them there. Follow the version in `.agents/skills/`; the links
in this file open the newest one. If the skills are missing, run
`git submodule update --init .agents/shared-skills`.

### Branches and pull requests

- Inspect the working tree first and preserve existing work; use an isolated
  worktree when needed. If fetching fails, say so rather than using a stale branch.
- Never base new work on another work branch by default.
- Run the applicable checks before opening a PR. Skipped or queued stages are not
  verification.
- Fix lint findings in the code. Do not suppress a rule or raise a limit without
  explicit user approval.
- At completed task boundaries, report branch/PR/head, goal, checks, unresolved
  findings and next step.

### Documentation

Docs describe the system as it is now, for someone new to the project. They are
not a change log: commits, PR descriptions and Notion tickets record what changed
and why. Follow the
[write-project-docs skill](https://github.com/twhAuto/wh-agent-skills/blob/main/write-project-docs/SKILL.md)
for every doc edit.

- **Current state only.** No ticket IDs, PR numbers, before/after measurements, or
  change words such as "adds", "now", "no longer", "existing" or "former". State
  compatibility with older data or clients as part of today's contract (for
  example, "results without per-type figures omit these lists"), once, in the
  owning doc. Rollout steps for one change belong in its PR and ticket; operations
  guides keep only standing procedures.
- **One owner per fact.** State each fact in its owning doc and link to it from
  elsewhere instead of restating it. The rest of this file names the owning docs.
- **Name the setting, not its result.** A figure worked out from a setting or
  default goes stale when the setting changes. Write "one checkpoint per decision
  interval", not the multiple that follows from the interval, and state a default
  only in its owning doc.
- **Merge, don't append.** Put new behavior into the section that already covers
  its topic and rewrite that section so it still reads as one description. Do not
  add a section per feature, ticket or migration. Delete text the change made stale
  or redundant.
- **Keep each doc at its level.** Architecture docs cover boundaries, data flows,
  invariants and trade-offs. Developer guides say where code lives and how to
  change it, not what each function or test does. Leave UI timings, cache sizes,
  keyboard handling and test inventories to the code unless a reader needs them to
  act.
- **No doc change is a valid outcome.** Internal changes that alter no documented
  behavior need no doc edit; say so in the PR, after checking that the docs remain
  accurate.

Check links, diagrams, examples, paths and commands in every touched doc against
the working tree.

### Cross-review between Codex and Claude

Meaningful agent-authored PRs get one full review from the other agent through the
raise-pr and cross-review skills, then focused follow-ups for as long as another round is
worth it. Agents may post advisory review and author-response comments on PRs; the
[cross-review guide](https://github.com/twhAuto/wh-agent-skills/blob/main/cross-review/guide.md)
defines the procedure, comment format and limits.

- Batch changes before review. After each round, decide whether another one is worth it
  and say why in the author response; the guide says when to go on, stop or ask the user.
  Set `--allow-extra-round` only for a round that you decided on this way. Never omit
  `--pr`, delete comments, or retry failed model calls to get around the limit.
- Trivial wording, formatting and low-risk preference edits may skip review; record
  the reason. Authentication, permissions, deployment behavior and substantive logic
  always need review, whatever the diff size. If the user asks to skip review for a
  PR, skip it and say so.
- Verify findings before fixing them. Fix or dispute blocking findings; decline a
  non-blocking one in a line when its fix is not worth the added complexity. Test
  the fixes and leave unresolved findings visible. Review is advisory: it does not
  replace CI or authorize merging or deployment. Reviewers must not edit the change or
  invoke another reviewer.
<!-- shared-rules:end -->
