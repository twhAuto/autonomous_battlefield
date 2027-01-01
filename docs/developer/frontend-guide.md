# OrdinalFrontier Frontend Guide

[Codebase index](codebase-guide.md) · [System architecture](../architecture/system-architecture.md)

Read by task: [routes](#routes-and-session) · [faction editing](#faction-editor) ·
[battle requests](#battle-data-lifecycle) · [inspector](#inspector-and-historical-context) ·
[map](#map-layout-and-motion) · [styles](#shared-contracts-and-styles) · [verification](#verification)

## Frontend organization

The frontend is a React/Vite single-page application.

| Area | Responsibility |
| --- | --- |
| [`app/App.tsx`](../../frontend/src/app/App.tsx) | Shared layout and route table |
| [`features/auth/api/auth.ts`](../../frontend/src/features/auth/api/auth.ts) | Session discovery, login, and logout client |
| [`features/profile`](../../frontend/src/features/profile) | Display-name rules, the signed-in name, the save request (`api/profile.ts`), the shared form, the first-sign-in prompt and the profile page |
| [`shared/api/request.ts`](../../frontend/src/shared/api/request.ts) | API base URL, cancellation-preserving network error mapping, and opt-in unauthorized-session notifications |
| [`features/factions/api/factions.ts`](../../frontend/src/features/factions/api/factions.ts) | Typed faction and ruleset requests |
| [`features/battles/api/battles.ts`](../../frontend/src/features/battles/api/battles.ts) | Typed scenario, profile, battle, allowance, history, event, view, control, and decision requests |
| [`features/factions/pages/CreateFactionPage.tsx`](../../frontend/src/features/factions/pages/CreateFactionPage.tsx) | Faction profile editor and background generator |
| [`features/factions/pages/FactionsPage.tsx`](../../frontend/src/features/factions/pages/FactionsPage.tsx) | Faction registry with each faction's creator and authorized edit links; deletion lives in the editor's Danger zone |
| [`features/battles/pages/CreateBattlePage.tsx`](../../frontend/src/features/battles/pages/CreateBattlePage.tsx) | Scenario (default `frontier-siege`), participants, controllers, tick-limit selection, and the caller's battle allowance |
| [`features/battles/components/ControllerSelect.tsx`](../../frontend/src/features/battles/components/ControllerSelect.tsx) | Scripted or model controller with dependent model and effort selectors (default Low effort), shared by battle and league setup |
| [`features/battles/components/MapPreview.tsx`](../../frontend/src/features/battles/components/MapPreview.tsx) | Static terrain and castle-spawn preview of the selected scenario map |
| [`features/battles/pages/BattleHistoryPage.tsx`](../../frontend/src/features/battles/pages/BattleHistoryPage.tsx) | Status- and rules-version-filtered history table/cards with each battle's rules version and who started it, cursor navigation, refresh, and detail links |
| [`features/battles/components/RulesVersionSelect.tsx`](../../frontend/src/features/battles/components/RulesVersionSelect.tsx) | Rules-version filter that battle history, the league list and Statistics share: every version, or one that recorded battles ran on, with the current version marked |
| [`features/battles/pages/BattlePage.tsx`](../../frontend/src/features/battles/pages/BattlePage.tsx) | Route-level composition, selected panel, and control actions |
| [`features/auth/pages/LoginPage.tsx`](../../frontend/src/features/auth/pages/LoginPage.tsx) | Local-password login form used only in the development auth mode |
| [`features/admin/pages/AdminSettingsPage.tsx`](../../frontend/src/features/admin/pages/AdminSettingsPage.tsx) | Persistent provider/profile switches, allowed roles for each profile and for each of its model options, save/conflict states, and entry to read-only role preview |
| [`features/battles/components/HexBattleMap.tsx`](../../frontend/src/features/battles/components/HexBattleMap.tsx) | Hex-map visualization, movement routes, tracking arrows, attack outcomes, and accessible unit animation |
| [`features/battles/components/PlayerStatusPanel.tsx`](../../frontend/src/features/battles/components/PlayerStatusPanel.tsx) | Null-safe spectator summaries, economy/building overview, and grouped living units |
| [`features/battles/components/TypeStatistics.tsx`](../../frontend/src/features/battles/components/TypeStatistics.tsx) | After-action unit and building tables by type and the upgrade timeline; renders nothing for a result without per-type figures |
| [`features/leagues/api/leagues.ts`](../../frontend/src/features/leagues/api/leagues.ts) | Typed league list, read, create and cancel requests, and entrant disqualification |
| [`features/leagues/pages/CreateLeaguePage.tsx`](../../frontend/src/features/leagues/pages/CreateLeaguePage.tsx) | League setup: name, 8 or 16 entrants with faction, group and controller, maps, timing, and estimates of battles, duration and model decisions; `?from=<league id>` pre-fills the form from that league, and copied factions, maps, profiles, models or efforts that no longer exist block starting until replaced |
| [`features/leagues/pages/LeaguePage.tsx`](../../frontend/src/features/leagues/pages/LeaguePage.tsx) | Rules versions its battles ran on, running battles with tick progress, each group's placements, win and loss records and five matches, the knockout bracket, and fixtures with battle links and tiebreak winners (`components/LeagueStandings.tsx`), each entrant named with its controller, and [disqualifications](../architecture/api.md#leagues), refreshed while the league runs; for Admins, cancellation, disqualification of an entrant picked from the page header (`components/DisqualifyEntrant.tsx`), and **START AGAIN** into a pre-filled setup |
| [`features/analytics/pages/AnalyticsPage.tsx`](../../frontend/src/features/analytics/pages/AnalyticsPage.tsx) | The Statistics page uses URL-backed league, rules-version and fallback filters across the leaderboard and detailed tables. It excludes battles with fallbacks by default. |
| [`features/analytics/components/EloLeaderboard.tsx`](../../frontend/src/features/analytics/components/EloLeaderboard.tsx) | Controller rankings and history comparison. Ratings are provisional until a controller completes ten rated battles. Peak Elo includes the starting rating. [`EloMatch.tsx`](../../frontend/src/features/analytics/components/EloMatch.tsx) shows rating changes in battle results. |
| [`features/analytics/components/WinRateChart.tsx`](../../frontend/src/features/analytics/components/WinRateChart.tsx) | Win rate per controller with its 95% interval |
| [`features/admin/pages/MembersPage.tsx`](../../frontend/src/features/admin/pages/MembersPage.tsx) | Managed Player and Tester invitations, role changes, removal, sync retry, and game link (Admins only, when enabled) |
| [`shared/components/Emblem.tsx`](../../frontend/src/shared/components/Emblem.tsx) | Saved faction symbol with name-derived colors |

## Routes and session

Home and primary navigation share destinations in this order: Stage battle,
Factions, Battle history, Leagues and Statistics.
Admin appears only in primary navigation for Admins outside role preview.
The compact home has no promotional hero. Factions
combines directory access with its Create faction action; the creation and
editing routes keep the Factions navigation item active.

Routes: `/` (Home), `/battles/new`, `/battles`, `/battles/:id`, `/factions`,
`/factions/new`, `/factions/:id/edit`, `/profile`, `/leagues`, `/leagues/new`,
`/leagues/:id`, `/analytics`, `/admin`, and `/admin/members`. League and statistics
routes mount for every role. The league setup form at
`/leagues/new`, the start, cancel and disqualify actions, and the admin routes are only for
Admins outside role preview; anyone else opening `/leagues/new` gets the not-found
page. `/admin/members` also requires the session's `members` capability. Unknown
paths render a not-found page. Guests, including in Guest preview, get no Stage
battle destination or creation links, the not-found page at `/battles/new`,
`/factions/new` and `/factions/:id/edit`, and a view-only banner;
`usePermissions().play` gates these, and `canManage` is false for them.

A Player or Tester whose session has no `displayName` sees only the blocking
**Choose your display name** screen, with a Log out action, until a name is saved;
Admins, including in role preview, and Guests never see it. The form checks the
[display-name rules](../architecture/api.md#display-names) before sending and shows
the server's reason, including a taken name, when a save fails. The top bar shows
**Signed in as** the display name, `Admin` or `Guest` beside Log out, and the mobile
menu shows the same label instead of the account ID. For Players and Testers the
label links to `/profile`, which mounts only for them and changes the name. Battle
history rows and the battle header show **Started by** and faction cards
**Created by** with the server's `ownerName`, and show nothing when it is absent.

The shell shows the signed-out screen after a successful logout or an HTTP 401
confirming that the session is no longer authenticated. An Access logout instead
shows a signing-out screen, with no actions, while the browser leaves for
`/cdn-cgi/access/logout`. If the browser stays, such as after a cancelled
unsaved-changes prompt, the Access session is intact, and the screen's advice to
reload returns to the app. If the request otherwise
fails, it retains the current screen and shows an accessible retry message; it cannot confirm that the server session ended. Component tests
cover local-password and Access sessions, and browser tests cover retry on desktop
and mobile. The footer displays the product name without a hardcoded build number.

Ordinary pages hide identifier and copy controls; internal IDs remain in API requests
and routes. Inspection payloads and entity tooltips retain IDs for debugging.

Feature-specific API clients live in `src/features/<feature>/api`; common HTTP transport lives in `src/shared/api`. Page components should consume typed client functions rather than duplicating `fetch` calls.

## Faction editor

The editor's emblem picker saves the `emblem` identifier with the profile, and the
registry and battle setup render the same identifier.
`shared/domain/emblems.ts` owns the frontend identifiers and labels;
`shared/components/Emblem.tsx` draws each symbol with name-derived colors and falls
back to Star for missing or unknown identifiers. Adding a symbol also changes the
backend lists named in the [feature map](backend-guide.md#feature-map).

`features/factions/presentation/availability.ts` distinguishes failed status reads,
unavailable service, exhausted allowance, cooldown, and active work. Quota/reset details appear only for an available service. Retry reads do
not activate providers or configure credentials, and manual editing stays enabled.
Controller menus show available profiles; unavailable integrations have a separate
status disclosure. Inspection permissions govern model/execution details.
Faction deletion is offered only in the authorized editor's Danger zone. It keeps
the named registry-removal confirmation, disables repeat submissions, leaves failed
deletions on the editor, and navigates to the directory after success.

A generated background stays in an editable preview until **Use background**;
**Discard** and errors leave the current profile fields intact, and saving the
faction remains a separate explicit action. Manual background editing works while
generation is disabled.

`CreateFactionPage` keys its editor by route identity. Switching between creation
and editing, or between factions, starts fresh form, loading, and error state and
cancels the previous editor's load.

`usePermissions().atFactionLimit` applies the Player
[faction limit](../architecture/api.md#factions) to a loaded faction list. For a
Player who owns a faction, the Factions page and `/factions/new` show
`factionLimitMessage` from `features/factions/limits.ts` instead of the create
action or form, and the API's `409 conflict` maps to the same message. When the
list cannot be read, creation stays available and the API decides.

## Battle data lifecycle

The battle feature's `hooks/` directory owns status, event, and decision-history requests. Each hook preserves its own polling cadence, retries, cancellation, and terminal-state handling. `components/AIDecisionPanel.tsx`, `components/EventConsole.tsx`, and `components/BattlePresentation.tsx` own the panels and visual presentation; shared UI state types live in `types.ts`. There is no WebSocket or server-sent-event client.

`BattlePage` keys its detail component by battle ID, resetting controls and cached
views when navigating between battles. The main battle snapshot supplies the full
map.

`useBattleEventStream` owns one cancellable request loop per selected attempt.
Initial loading, polling, and manual refresh cannot overlap. Status changes fetch
from the retained cursor, including the final events after completion, stop, or
failure. Full incremental pages for the current attempt drain immediately; live
polling otherwise waits one second. Historical attempts load on selection and
manual refresh. Errors retain loaded events and expose retry. The buffer remains
deduplicated by sequence and bounded to the latest 500 events. Retrying a failed
initial load still requests the latest page; after a successful load, retries
resume from the retained cursor. After a failed request on the live current attempt,
the hook retries automatically after 2, 4, 8 and 16 seconds, then every 30 seconds
until a request succeeds or the battle settles. Terminal and historical attempts wait
for manual retry. A new current attempt is followed during render, so no request is
sent for the attempt it replaces.

`useBattleStatus` cancels polling when a control returns a terminal status.
`useBattleStatus.test.ts` verifies that a late in-flight response cannot overwrite
an operator stop or schedule further polls.

[`useSmoothSpectator`](../../frontend/src/features/battles/hooks/useSmoothSpectator.ts)
buffers a bounded sequence of states for the current attempt. It takes adjacent
states from status polls and fills gaps with the
[spectator endpoint](../architecture/api.md#battle-replay). A separate display
timer advances one tick at a time, bounded by the latest status. Session storage
keeps the viewing tick, speed and pause state for the battle's navigation entry.
On refresh the viewer requests frames from that tick for the same attempt.
Changing attempts discards queued states. A failed batch returns the viewer to
live updates. Playback works without session storage but loses its position on
refresh.

`useBattleReplay` plays a settled battle from `GET /v1/battles/{id}/replay`
segments. It debounces seeks, so dragging the timeline loads only the segment where
it stops, prefetches the next segment while one plays, and shows BUFFERING while it
waits. Only the segments nearest the current tick stay in memory. A failed segment
stops playback and keeps a retry; leaving the page aborts outstanding requests.

`BattleHistoryPage` fetches on entry, filter or page navigation, retry, and manual
refresh; it does not poll. URL parameters keep the status and rules-version filters,
current cursor, and prior cursors for Previous and browser navigation, and refresh
returns to the newest page with the same filters. Obsolete requests are aborted and their results
ignored.

## Battle page layout

`BattlePage` lays the live battle out as a command center. At desktop widths
(over 1000px) the page spans the full window and fits one viewport height: a
single command band (`BattleHeader` with the scenario, tick progress, outcome and
controls, a connection badge while the battle is active, and for a league battle a
link to its league and its group match or knockout tie), one
faction strip per participant, then the map filling the remaining height beside the
inspector. The title states the battle's status, so the band repeats neither status
nor attempt. The map legend and selected-entity details float over the map, so
opening them never resizes the map viewport (which would refit and lose pan and
zoom). The inspector can be widened or hidden to a rail; focus moves to the
replacement control. Narrower screens stack the same regions in document order and
keep the map's aspect ratio.

**Stage a battle** offers two modes. In **Normal**, **Tick duration** paces
the engine and the viewer follows live updates. In **Forward Planning** (the
default), the engine runs at maximum speed and **Tick duration** paces playback.
Switching modes preserves the tick duration and decision interval. Staging
passes the viewing choice through navigation state so the viewer can load tick
zero even when the first poll finds the match complete. A direct link to a
running battle opens live. **Buffered playback** lets a viewer follow a Normal
battle on a separate clock. **Pause playback**, **Resume playback** and the
speed selector affect only that viewer. At 1× the viewer uses the selected
tick duration.
While viewing delayed ticks, the map, faction strips and current-attempt
inspector follow the viewing tick. The progress bar and operator controls
follow the engine. Pausing the battle holds playback. **Go live** jumps to the
engine tick. When the engine finishes, the viewer can watch the remaining ticks
or choose **Skip to results**. Leaving playback or reaching the end prevents a
refresh from replaying the opening.

A settled battle opened from history shows its after-action statistics (`BattleStatistics`),
including each faction's totals, units and buildings by type, and upgrade timeline.
Spectators watching a live battle in 3D stay on the battlefield at the final tick
and can choose **Show results** to open the statistics. Each faction's card heading and
the header's outcome name the faction with the same model label as its faction strip;
the winner's card is marked **Winner**. The covered map is inert, so
keyboard and assistive-technology users reach the results first. The results' header is a
map toolbar led by **Show map**; the map's toolbar is led by **Show results** in the same spot,
size and style, so switching views never moves the control. Focus moves to the replacement
control.
Narrower screens show the results in place of the map. A battle without a map lists
its results below the page.

A completed, stopped or failed battle offers **WATCH REPLAY** under its tick
progress and, for a league battle, **BACK TO LEAGUE** to the league page. `components/BattleReplay.tsx` then replaces the faction strips and map in
the same grid areas, with playback controls (restart, step, play/pause, a timeline
slider and speed) above the map. The **2D** and **3D** views share one replay
clock, so switching preserves the tick, speed and play state. **Fullscreen**
keeps the playback controls visible in browsers that support the Fullscreen API.
**Exit fullscreen** returns to the embedded replay. Faction strips show the frame's gold, units,
buildings, castle health and production, and the plan applied by that tick. The
inspector keeps the final state and the full event history. Sequential ticks animate
like live updates; a backward seek jumps. **EXIT REPLAY** returns to the final state,
with any results over the map again.

## Inspector and historical context

`BattlePage` owns battle controls. `components/BattleInspector.tsx`
owns the independent System/player dropdown, shared inner tab, and scoped context
cache. `InspectorTabs.tsx` implements keyboard navigation. System shows a player
comparison, attempt-selectable events, and the next production window (or pending
opening purchase) with the per-faction recruit limit. The engine computes
`production`; `presentation/production.ts` only formats it.

Player headers show current gold, living units, castle health, and snapshot tick.
Overview groups buildings and economy totals; Units groups living entities with
HP/coordinates; Faction shows the saved profile. Navigation stays above the
scrolling content region. Hidden sections remain mounted to preserve filters and
expanded decisions. Changing battle or attempt resets the inspector.

`AIDecisionPanel` preserves decision expansion as history arrives.
`DecisionContextPanel.tsx` loads observations only for active, expanded decisions,
caches by battle/attempt/request, and aborts and ignores obsolete responses.
Decision history also rejects responses for an obsolete battle or attempt.

`GET /v1/battles/{id}/decisions/{requestId}/context?attempt=N` reads the persisted
observation. Backend `internal/battle/api/decision_context.go` routes the request;
`internal/battle/service/decision_context.go` checks battle, attempt, request, and
observation scope through repository `GetDecision`. Its public projection includes
historical identity, economy, faction-visible view, legal choices, prior plan,
memory, and knowledge; provider metadata and capabilities are excluded.
`initialContext` is a reconstructed projection, and `availableUnitDetails` is the
frozen reference snapshot; the inspector labels them **Agent context
(reconstructed)** and **On-demand unit reference**. Legacy observations can return
`context: null`. Participant background and doctrine come from the scenario snapshot.

The inspector distinguishes observation ticks from its current-resource header.
Plans describe intent; events provide execution evidence. A running decision does
not prove MCP connectivity. Private reasoning and tool-call traces are not exposed.

`EventConsole` preserves filtering and payload expansion. `presentation/events.ts`
owns summaries and Key events/Combat/Economy/All events categories. Key events is
the default; All events includes unknown types. Presets and exact-type filters
operate on loaded history without changing cursor requests, attempt selection, or
server records. Details retains original fields and JSON. Mobile shows ten matching
rows initially; Show more reveals loaded rows. A polite status announces counts.

## Map layout and motion

[`HexBattleMap.tsx`](../../frontend/src/features/battles/components/HexBattleMap.tsx)
draws the SVG map: entity icons, HP bars, movement routes, tracking and
fixed-position attack markers, tower fire, healing lines and death markers. Each
faction's [territory](../game/game-rules.md#construction-and-training) is tinted in
its faction color. When the battle response sets `contestedTerritory`, overlapping
territory is hatched instead and the legend explains it is closed to construction;
otherwise overlapping tints blend. A tile's tooltip names the faction whose territory
it is, or the factions contesting it. Pages can add toolbar controls through the `actions`
prop, which the expanded dialog leaves out, and mark the inline map `covered` to make
it inert beneath page content.
`features/battles/battles.css` and `map.css` own the battle layout; browser tests
assert the rendered map aspect ratio. Layout values, breakpoints and animation
timings live in the CSS and components with their tests, not in this guide.

Live battles and replays open on the tactical map. Both use
[`Battlefield.tsx`](../../frontend/src/features/battles/components/Battlefield.tsx)
to switch views. Choosing **3D** loads Three.js through
[`BattleWorld.tsx`](../../frontend/src/features/battles/components/BattleWorld.tsx).
Both views use the same displayed snapshot. In 3D, left drag pans and right
drag orbits the current focus. Status refreshes preserve the camera while the map
and faction identities stay the same. Only consecutive ticks of the same attempt
animate. Live mode jumps to the latest state when polls skip ticks. Buffered
playback and finished replays can show the intervening ticks.

The [world renderer](../../frontend/src/features/battles/world/scene.ts) owns the
perspective camera and WebGL resources. Tune **Ground view**, **Fit battlefield**
and the countryside palette and density in [`world/settings.ts`](../../frontend/src/features/battles/world/settings.ts).
Each `lighting` entry controls sunlight, fill, clouds and haze in
[`world/atmosphere.ts`](../../frontend/src/features/battles/world/atmosphere.ts)
and appears in the lighting menu. Switch presets while paused to compare the
same view at the same tick.

The renderer shares hex coordinates and movement routes with the tactical map
through [`presentation/hex.ts`](../../frontend/src/features/battles/presentation/hex.ts).
The height function in `world/terrain.ts` keeps scenery, units and markers on the
same surface. Elevation and tracks are purely visual. Change ground textures
and placement in [`world/landscape.ts`](../../frontend/src/features/battles/world/landscape.ts)
and the instanced tree and grass shapes in [`world/vegetation.ts`](../../frontend/src/features/battles/world/vegetation.ts).
The renderer caches scenery and depth until the camera, lighting or detail
setting changes.
If WebGL 2 is unavailable or the graphics context is lost, the map returns to 2D
and live updates or replay playback continue.

**High** is the default. It loads models for the types in the current frame
and uses textured 3D branches from
[`world/canopy.ts`](../../frontend/src/features/battles/world/canopy.ts).
Close views also show fine grass and focused shadows.
**Low** uses simpler trees and the instanced miniatures in
[`world/figures.ts`](../../frontend/src/features/battles/world/figures.ts) and
[`world/buildings.ts`](../../frontend/src/features/battles/world/buildings.ts).
Zooming and switching between 2D and 3D preserve the selection. Each type
keeps its miniature while loading or if its model fails.

To replace a model, export a self-contained GLB named for its type ID, with the
ground at Y=0, Y up, forward along +Z, embedded textures and a material named
`Faction` for the tinted surfaces. Pause in **Ground view** to compare both
factions and detail levels. The exporters run from `frontend/` with dependencies
installed and overwrite the selected files. Omit type IDs to rebuild a whole set.
The [unit exporter](../../frontend/scripts/units/optimize.mjs) simplifies each
material group before writing the GLB. Check thin trim, joint seams and cloth
edges at close range after changing its tolerance.

| Asset | Model contract | Regenerate |
| --- | --- | --- |
| [Units](../../frontend/src/features/battles/world/units) | Skinned faction material and in-place `Idle`, `Walk`, `Run`, `Combat` and `Death` clips. Tune scale and marker height in `unitSettings`. | [`node scripts/units/export.mjs ranger`](../../frontend/scripts/units/export.mjs) |
| [Vanguard](../../frontend/src/features/battles/world/vanguard.glb) | Same contract as other units, with a separate exporter. | [`node scripts/vanguard/export.mjs`](../../frontend/scripts/vanguard/export.mjs) |
| [Buildings](../../frontend/src/features/battles/world/buildings) | Center the foundation on the hex in world units. An optional `FlagFlutter` morph target moves the banner. Set `buildingHeights` above the highest point for construction and marker clearance. Legacy Watchtower uses `defense_tower.glb`. | [`node scripts/buildings/export.mjs castle`](../../frontend/scripts/buildings/export.mjs) |

The 3D viewer samples poses and [projectiles](../../frontend/src/features/battles/world/projectiles.ts)
from the same tick progress. Keep attacks in place with feet planted. Match
melee contact and ranged release to
[`shotTiming.json`](../../frontend/src/features/battles/world/shotTiming.json).
Regenerate the affected unit assets after editing those timings. Flight follows
the recorded target or fixed hex. A settled tick shows the recorded outcome.
[`world/particles.ts`](../../frontend/src/features/battles/world/particles.ts)
places dust along verified routes and sparks at confirmed hits.
[`world/construction.ts`](../../frontend/src/features/battles/world/construction.ts)
uses consecutive frames to stage construction and collapse. A recorded
zero-health building leaves rubble until another structure occupies its hex.
Seeking restores the settled scene without replaying those transitions.

- Animation follows server data only. A unit moves along its recorded
  `movementPath` when the path starts at its last displayed position; otherwise it
  jumps. The UI never infers multi-hex routes.
- Impact and death markers come from the current tick. Only the tactical map
  nudges attackers forward. Polling and map controls do not replay effects. Reduced-motion
  preferences disable motion and transitions.
- Faction views show allied deaths and visible enemy deaths only; disappearance
  alone never creates a death marker.
- **Fullscreen** on the tactical map opens a native modal dialog that keeps map position and selection.
  Opening, closing or resizing it fits the board again; live tick updates keep the
  current camera. Keyboard panning uses the native "Pan with arrow keys" button.

`FactionSummaries.tsx` shows each participant's decision activity, gold, units,
buildings and castle health from spectator state, from the full battlefield, edged in
the same faction color as its map units (`presentation/factions.ts`). Units count
living units plus paid units in training, the total the engine caps, shown against
the battle's `maximumUnits` when the ruleset has a cap; buildings exclude the castle.
Each strip also
carries that faction's production chips, one upgrade chip with an icon per owned
upgrade (the highest level per general track, with its numeral) and a plan
disclosure. Every strip control is one 44 px touch target tall; an
upgrade chip too wide for its column wraps its icons and grows instead of overflowing.
Production and upgrade chips wrap in their own column beside the plan. Chips and the plan share one exclusive `<details name>` group per
strip, so opening one closes the others. Hovering an upgrade icon shows its name and
effect; the chip's disclosure lists every owned upgrade with its effect for touch,
keyboard and screen-reader users. Failed-battle reasons in the header are
never clamped. Paused battles override decision activity, settled battles show none
(the title states the outcome), and Go `null` collections are treated as empty.
A model-controlled participant's heading also shows its model identifier and any
reasoning effort.

## Entity presentation

[`EntityIcon.tsx`](../../frontend/src/features/battles/components/EntityIcon.tsx)
supplies the SVG artwork for the fourteen unit and nine current building types (plus legacy Watchtower), reused by the
map, roster, building overview and legend. `presentation/entities.ts` owns type
labels and readable references such as `Iron Legion · Ranger #12`, derived from the
sequence embedded in generated IDs so deaths, polling and older attempts never
renumber entities. Full IDs stay in tooltips and raw payloads; freeform AI prose
and raw JSON are shown unchanged.

[`UpgradeIcon.tsx`](../../frontend/src/features/battles/components/UpgradeIcon.tsx)
draws upgrade artwork in the same style: one glyph per general track and unit
unlock, and the improved unit's icon beside an effect glyph for each
specialization. `presentation/upgrades.ts` owns upgrade labels, effect text and art
keys; the effect text states the shipped catalog's bonuses, so update it with any
ruleset that changes them. The
faction strip chip, the inspector's owned-upgrade list and AI decision cards'
upgrade orders use it; decision cards also show unit and building icons beside
recruitment and construction orders.

## Shared HTTP transport

`shared/api/request.ts` accepts API paths and applies the configured base URL
(`VITE_API_URL` in builds). `vite.config.ts` rejects a `VITE_API_URL` that is not
an HTTP(S) origin, because the image's
[Content-Security-Policy](../architecture/system-architecture.md#browser-delivery)
allows connections only to that origin. The Vite development proxy defaults to
`http://localhost:8080`; set the server-only `DEV_API_PROXY_TARGET` in the frontend
env files or shell to point it elsewhere. `createApiClient` preserves abort errors and wraps network failures in the feature's error type. Authentication disables global unauthorized notifications so login/session failures are handled locally. Feature clients, including faction ruleset discovery, use this common error handling and retain HTTP status messages; battle stop/pause/resume share one response mapper.

## Responsive navigation and forms

`AppLayout` owns the mobile menu, account actions, Escape/focus handling and skip
link. `useMobile` shares the shell's mobile breakpoint. `ResponsivePreview` keeps
form previews after the controls and collapses them on mobile. Responsive and interaction rules live with the shell, feature, or shared component
that owns them; global accessibility defaults live in `shared/styles/accessibility.css`.
Navigation and preview tests cover disclosure behavior and responsive changes.

## Shared contracts and styles

`shared/api/generated.ts` holds the types of the schemas in
[`openapi.yaml`](../architecture/openapi.yaml), and of the request and successful
response that an operation describes inline. `npm run generate:api` writes the file, and
`npm run lint` fails when it differs from the document. Never edit it: change the
document, which the backend tests compare with the served bodies, and generate again.

Each schema keeps its name, and an inline body is named after its operation, such as
`ListFactionsResponse`. Feature API clients import these
types and re-export the ones their pages use, some under the feature's own name. A
hand-written type belongs in the frontend only when it describes something other than a
body, such as `BattleRun`, a battle whose displayed state may lag behind the engine, or
the UI state in `battles/types.ts`. Types do not check a response at run time.

`shared/domain/leagueMatches.ts` names league stages, group matches and knockout ties
for the league pages and a league battle's header.

`src/styles.css` is the single stylesheet entry point, imported by `App.tsx`.
It loads shared foundations, then shell and feature styles, and finally shared
accessibility defaults to preserve their cross-feature cascade:

- `shared/styles/base.css`: tokens, resets, common page/status elements, and the
  DM Mono and Manrope fonts from the `@fontsource` packages. The image's
  Content-Security-Policy allows only same-origin scripts, styles, fonts and images,
  so bundle any new asset instead of loading it from another site.
- `shared/styles/forms.css`: shared forms and preview panels.
- `shared/styles/accessibility.css`: cross-feature typography, focus, target sizes, and mobile form/page defaults, loaded last.
- `shared/components/Emblem.css` and `ResponsivePreview.css`: reusable visuals.
- `app/shell.css` and `pages/HomePage.css`: navigation, layout, and the home page.
- `features/{auth,admin,factions}/*.css`: feature-owned styles.
- `features/battles/battles.css` and `map.css`: battle panels/history and map visuals.

Keep responsive and interaction rules in the owning stylesheet. Changes to
shared rules require desktop/mobile browser checks as well as component tests.

## Verification

`npm run format` formats the application, its tests, the browser suite and the asset
scripts with Biome, and `npm run format:check` fails on a file it would change.
`npm run lint` runs Biome's lint rules over the same files, fails on warnings too, and
checks the [generated API types](#shared-contracts-and-styles). [`biome.jsonc`](../../frontend/biome.jsonc) holds the format settings and the
cognitive-complexity limit, and gives the reason for each rule it turns off. To keep
code that a rule reports, put a `biome-ignore` comment with the reason directly
above it. `useExhaustiveDependencies` reports missing effect dependencies but
accepts extra ones, because refresh counters rerun effects that way.

The Playwright suite in `frontend/e2e/` runs against a local Vite server in desktop
and mobile Chromium. `frontend/e2e/fixtures.ts` intercepts the complete API
boundary; unexpected requests fail the test. Use these fixtures to verify user
journeys, role visibility, keyboard access and responsive layouts without a live
backend or production mutations.

A Content-Security-Policy violation reported by the browser also fails the test.
The Vite server sends no policy, so to check a policy or asset change, serve the
built image on the suite's port and run the suite from `frontend/`. Outside CI,
Playwright reuses that server instead of starting Vite:

```bash
docker build -t battlefield-frontend-csp frontend
docker run --rm -d --name battlefield-frontend-csp -p 127.0.0.1:4173:8080 \
  -e API_UPSTREAM=127.0.0.1:9 battlefield-frontend-csp
(cd frontend && npx playwright test)
docker rm -f battlefield-frontend-csp
```

See [frontend commands](../../frontend/README.md#commands) for browser setup,
coverage and reports, and [coverage gate details](ci.md#coverage-gate-details) for
thresholds. Jenkins archives failure screenshots, traces and the HTML report; a
missing report fails the stage.

The frontend build enables TypeScript `noUnusedLocals` and `noUnusedParameters`
alongside strict type checks.

Forests, gold mines and rocks have distinct SVG silhouettes via `TerrainGlyph.tsx`,
terrain colors and accessible descriptions. When `state.goldMines` is present, each
mine carries a badge with its gold left (compact, such as 1.2K) and a bar of its share of
the reserve, drawn above entities so a building on the mine never hides it; the tile
description gives the exact figures, depleted mines are dimmed,
and the player overview totals the gold left in the mines a faction holds. Selecting a living building highlights its
construction radius. Production-building details show their `trains` roster, selected unit, on/off setting,
remaining/total ticks, progress and blocked exits. `BuildingProduction.tsx`
also shows every living production source as a chip in its faction strip to all
viewers, including gold waits, unit-limit waits, locked-unit waits (`lock`) and pending activation. Production controls belong to the AI; the viewer
is read-only. Historical batch queues retain their FIFO presentation. Current castles
show the Barracks roster, their queue, attack/range stats and tower-fire visuals.
In historical snapshots without `trains`, populated queues still display, but empty
legacy castle/Barracks queues have no training-capability label because absence of
the field alone does not identify their historical production rules. Dead buildings are omitted from the map, selection details and
range overlays immediately, while history can still use their saved identities.
The radius overlay shows reach; terrain, occupancy and spacing still determine
actual legal placements in the engine.
