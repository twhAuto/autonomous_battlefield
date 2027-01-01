# Documentation

Start with [game rules](game/game-rules.md) to understand battles,
[local setup](developer/local-setup.md) to run the application, or the
[codebase guide](developer/codebase-guide.md) to find the implementation.
[System architecture](architecture/system-architecture.md) explains runtime
components. Production is operated from
[`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra/tree/main/docs/operations),
which has the runbooks. Return to the [project overview](../README.md) for capabilities
and the repository map.

Guides are grouped by purpose: game guides explain battle rules and scenario
mechanics; developer guides explain working on the repository; architecture guides
describe runtime components and technical contracts.

## Game rules and scenarios

| Guide | Use it for |
| --- | --- |
| [Game rules](game/game-rules.md) | Battle lifecycle, combat and win conditions |
| [Frontier Siege](game/frontier-siege.md) | Expanded roster, structures, map and balance probes |

## Developer guides

| Guide | Use it for |
| --- | --- |
| [Local setup](developer/local-setup.md) | Kind development, credentials, model controllers and standalone services |
| [Local Kubernetes deployment](developer/local-kubernetes.md) | Building, deploying, inspecting and removing the dev Kind deployment stage by stage |
| [Codebase guide](developer/codebase-guide.md) | Source ownership, entry points and change paths |
| [Component map](developer/component-map.md) | Generated table of which internal packages each backend binary links |
| [Backend](developer/backend-guide.md) | Go packages, persistence, worker behavior and backend verification |
| [Frontend](developer/frontend-guide.md) | React features, state, shared components and browser tests |
| [Tooling](developer/tooling-guide.md) | Script ownership, test layout and CI implementation |
| [Contributor CI](developer/ci.md) | Reproducing build, coverage, security and browser checks |
| [Reuse in another game](developer/reuse.md) | What a second game could take, what belongs to the battlefield, and the order of a separation |
| [Releases](developer/releases.md) | Image versions and reuse, the release file, and releases that change battle rules |
| [Battle diagnostics](developer/battle-diagnostics.md) | Battle traces, decision latency, load tests and failure drills |
| [Result cache](developer/result-cache.md) | Optional Redis cache for completed battles |
| [Claude CLI](developer/claude-cli.md) | Subscription login, provider restrictions and troubleshooting |
| [Antigravity CLI](developer/antigravity-cli.md) | Subscription login, local bridge and troubleshooting |
| [Content authoring](developer/content-library.md) | Versioned unit libraries, rulesets and scenario selections |
| [AI comparisons](developer/ai-comparisons.md) | Scripted evaluations, live-provider opt-ins and report interpretation |
| [AI development policy](developer/ai-development-policy.md) | Contribution and artifact-assurance requirements |
| [Cross-review](https://github.com/twhAuto/wh-agent-skills/blob/main/cross-review/guide.md) | Bounded Codex/Claude review and PR handoffs |

## Architecture and contracts

| Guide | Use it for |
| --- | --- |
| [System architecture](architecture/system-architecture.md) | Runtime components, data flows, durability, security and topology |
| [AI decisions](architecture/ai-decisions.md) | Model runners, decision context, plan validation and fallback attribution |
| [Database](architecture/database.md) | Schema, process access, claim and admission rules, and migrations |
| [Configuration](architecture/configuration.md) | Environment files, identity and Secret boundaries |
| [Observability](architecture/observability.md) | Signal paths, telemetry contracts and reliability objectives |
| [HTTP API](architecture/api.md) | Authentication, permissions, errors, retries and battle-data behavior |
| [OpenAPI](architecture/openapi.yaml) | Machine-readable HTTP contract |

## Operations

Servers, delivery, access, monitoring, Jenkins and the CLI worker have their guides in
[`ordinalfrontier-infra`](https://github.com/twhAuto/ordinalfrontier-infra/tree/main/docs/operations).
The [infrastructure index](../infra/README.md) lists what this repository holds.
