// Generated from docs/architecture/openapi.yaml by scripts/generate-api-types.mjs.
// Do not edit: change the document and run `npm run generate:api`.

export interface ErrorEnvelope {
  error: {
    code: ErrorCode
    /**
     * Human-readable; may change between releases.
     */
    message: string
    /**
     * Equals the `X-Request-ID` response header and the server's `request_id`
     * log field. Omitted when no request identifier is in scope.
     *
     */
    requestId?: string
  }
}

/**
 * Stable. Add new values rather than renaming existing ones.
 */
export type ErrorCode =
  | 'invalid_request'
  | 'validation_failed'
  | 'unsupported_media_type'
  | 'method_not_allowed'
  | 'authentication_required'
  | 'permission_denied'
  | 'not_found'
  | 'conflict'
  | 'already_exists'
  | 'rate_limited'
  | 'internal_error'
  | 'service_unavailable'
  | 'not_implemented'

export type Role = 'admin' | 'tester' | 'player'

/**
 * A `guest` signed in through the guest Access application, which is off unless
 * configured, and can only view. `ci` is the service identity of the production
 * smoke checks, which can only read the session and the scenarios.
 *
 */
export type SessionRole = 'admin' | 'tester' | 'player' | 'guest' | 'ci'

export interface Session {
  enabled: boolean
  authenticated: boolean
  /**
   * `cloudflare` in production, `local-password` for the local administrator
   * login, and `disabled-development` when authentication is off.
   *
   */
  mode: 'cloudflare' | 'local-password' | 'disabled-development'
  actor?: {
    id: string
    email?: string
    role: SessionRole
    /**
     * The caller's display name. Omitted when none is set, and always for
     * Guests and service identities.
     *
     */
    displayName?: DisplayName
  }
  capabilities?: {
    inspect?: boolean
    admin?: boolean
    members?: boolean
  }
}

/**
 * 3 to 24 letters, digits, spaces, hyphens or underscores, with no leading or
 * trailing space, unique ignoring case.
 *
 */
export type DisplayName = string

/**
 * Who owns the item, for display: `Admin` for anything an Admin owns, league
 * battles included; otherwise the owner's display name, or `Unnamed commander`
 * before they choose one. Never an email. Omitted when names cannot be read.
 *
 */
export type OwnerName = string

export interface LoginRequest {
  username: string
  password: string
}

export type FactionEmblem =
  'star' | 'crown' | 'shield' | 'swords' | 'wolf' | 'raven' | 'serpent' | 'tree' | 'leaf' | 'flame' | 'sun' | 'moon'

/**
 * Omitted or empty defaults to star on creation and preserves the saved choice on update.
 */
export type FactionEmblemInput = FactionEmblem | ''

export interface Faction {
  id: string
  ownerId: string
  ownerName?: OwnerName
  emblem: FactionEmblem
  name: string
  doctrine: string
  /**
   * Omitted when empty.
   */
  background?: string
}

export interface CreateFactionRequest {
  emblem?: FactionEmblemInput
  id: string
  /**
   * Trimmed before storage; must be non-empty.
   */
  name: string
  /**
   * Trimmed; non-empty and at most 4,000 Unicode characters.
   */
  doctrine: string
  /**
   * Optional; at most 1,000 Unicode characters.
   */
  background?: string
}

export interface UpdateFactionRequest {
  emblem?: FactionEmblemInput
  name: string
  doctrine: string
  background?: string
}

/**
 * Catalog data. Besides the listed fields: optional `structures`, and the
 * shared `buildings.maximumBuildingCount` limit (at most 16; ruleset v8 uses 12 and v9 uses 16, with up to 4 economy buildings). Production structures expose `trains`
 * arrays of supported unit IDs. Core v7 enables continuousProduction and starts each faction with only a castle,
 * which trains the Barracks roster and attacks enemies. Resolved buildings rules
 * include castleTrains (unit IDs), castleAttack (15) and castleRange (3).
 * Core v8 units may set `requiresUpgradeId`, the upgrade a faction must own before
 * training them; its bonus-free `gunpowder` and `knighthood` upgrades exist only as unlocks.
 * Fields vary by ruleset version.
 *
 */
export interface Ruleset {
  id: string
  version: string
  startingGold: number
  units: UnitRule[]
  /**
   * Repeating per-building unit selection and on/off settings; absent or false retains historical batch recruitment.
   */
  continuousProduction?: boolean
  /**
   * Each tick, the factions act in seat order with the first seat alternating, and equal-speed units of the two factions take turns; absent or false orders buildings and units by ID.
   */
  alternatingTurns?: boolean
  /**
   * Requires alternatingTurns. The first seat also changes from one decision window to the next, so neither seat leads every window; absent or false alternates on tick parity alone.
   */
  alternatingWindows?: boolean
  /**
   * Per-faction cap on living units plus paid units in training; absent or 0 is unlimited. Rulesets v8 and v9 use 40; v10 to v13 use 50.
   */
  maximumUnitCount?: number
  upgrades: UpgradeRule[]
  [k: string]: unknown
}

/**
 * A unit type's price and abilities.
 */
export interface UnitRule {
  id: string
  cost: number
  health: number
  attack: number
  defense: number
  speed: number
  movement: number
  range: number
  vision: number
  trainingTicks?: number
  requiresUpgradeId?: string
  class?: string
  minimumRange?: number
  attackMode?: AttackMode
  bonusAgainstClass?: string
  classDamageBonus?: number
  buildingDamageBonus?: number
  buildingPriority?: boolean
  preferredTargetClass?: string
  armorPiercing?: number
  healAmount?: number
  /**
   * Treatment range in hexes of a type with `healAmount`; omitted means one.
   */
  healRange?: number
  repairAmount?: number
  repairCost?: number
  repairCharges?: number
  scout?: boolean
}

/**
 * A one-time purchase with incremental bonuses. Level and specialization metadata describe the shared catalog; old snapshots may omit it.
 */
export interface UpgradeRule {
  id: string
  cost: number
  track?: string
  level?: number
  /**
   * Must be owned or ordered earlier in the same plan.
   */
  requiresUpgradeId?: string
  /**
   * Applies only to this unit type.
   */
  targetUnit?: string
  /**
   * Applies only to this class; mutually exclusive with targetUnit.
   */
  targetClass?: string
  /**
   * Only one upgrade ID in this group may be chosen per battle.
   */
  exclusiveGroup?: string
  movementBonus?: number
  rangeBonus?: number
  healAmountBonus?: number
  healRangeBonus?: number
  buildingDamageBonus?: number
  attackBonus: number
  defenseBonus: number
  economyIncomeBonus: number
}

/**
 * A map layout with shared battle settings and the full shared content catalog.
 */
export interface ScenarioSummary {
  id: string
  rulesVersion: string
  rulesetId: string
  tickDuration: string
  decisionIntervalTicks: number
  maximumTicks: number
  mapWidth: number
  mapHeight: number
  map: BattleMap
  allowedUnits?: string[] | null
  allowedUpgrades?: string[] | null
  allowedBuildings?: string[] | null
}

export interface ModelOption {
  id: string
  /**
   * Other identifiers that select this option, such as a provider alias for the same model; a selection naming one is frozen as `id`.
   */
  aliases?: string[]
  reasoningEfforts?: string[]
  defaultReasoningEffort?: string
}

/**
 * Players receive only `id`, `displayName`, `modelLabel`, `runtime`, `available`, and `modelOptions`.
 */
export interface ModelProfile {
  id: string
  displayName: string
  provider?: string
  /**
   * `api` or `cli` for an available profile; an unavailable one shows what the operator configured.
   */
  runtime: string
  /**
   * `local` or `cluster` for an available profile; an unavailable one shows what the operator configured.
   */
  scope?: string
  modelLabel: string
  modelOptions?: ModelOption[]
  available: boolean
  toolCapability?: boolean
  unavailableReason?: string
}

export type BattleStatus = 'queued' | 'running' | 'completed' | 'failed' | 'stopped'

export interface Controller {
  type: 'scripted' | 'model'
  profileId?: string
  provider?: string
  runtime?: string
  modelIdentifier?: string
  reasoningEffort?: string
}

export interface CreateBattleRequest {
  /**
   * Client-generated. A matching retry returns the existing battle; reuse with
   * different parameters returns `409 already_exists`.
   *
   */
  id: string
  scenarioId: string
  /**
   * @minItems 2
   * @maxItems 2
   */
  participants: [
    {
      factionId: string
      controller: ControllerSelection
    },
    {
      factionId: string
      controller: ControllerSelection
    },
  ]
  /**
   * Optional Go duration from 100ms to 10s inclusive. Omission or null uses the map default. Paces the viewer when smoothSpectator is true and the engine otherwise.
   */
  tickDuration?: string | null
  /**
   * Enable Forward Planning to run the engine without inter-tick waits and reserve the resolved tick duration for playback.
   */
  smoothSpectator?: boolean
  /**
   * Optional ticks between decisions after the opening; omission or null uses the map default. May exceed tickCount.
   */
  decisionIntervalTicks?: number | null
  /**
   * At most the scenario's `maximumTicks`.
   */
  tickCount: number
}

export interface Position {
  x: number
  y: number
}

export interface BattleMap {
  kind: string
  width: number
  height: number
  /**
   * Authored symbols: . ground, # rock, f forest (+3 troop defense), g gold mine (economy buildings only; finite gold under gold-mine rulesets, otherwise +5 economy income). Legacy b pads remain readable.
   */
  rows: string[]
  /**
   * @minItems 2
   * @maxItems 2
   */
  castleSpawns: [Position, Position]
  /**
   * Legacy authored pads; current maps return two null/empty entries and use building range.
   *
   * @minItems 2
   * @maxItems 2
   */
  economySites: [Position[] | null, Position[] | null]
  /**
   * Gold each mine on this map starts with. Scenario summaries report the effective value; frozen battle maps omit it when the ruleset default applies.
   */
  goldMineReserve?: number
}

/**
 * Simulation state at `tick`. Optional unit and building fields appear only in
 * rulesets that use them, and older snapshots may omit them; an absent field
 * uses documented legacy defaults. Faction views include all battlefield entities
 * and actions; see [api.md](./api.md#battle-state-and-visibility).
 *
 * The arrays are `null`, not `[]`, when empty — for example a newly queued
 * battle whose units have not yet been recruited. Treat `null` as empty.
 *
 */
export interface BattleState {
  battleId: string
  tick: number
  /**
   * True once the one-time opening purchase has run. Omitted until then.
   */
  openingComplete?: boolean
  factions: FactionState[] | null
  units: Unit[] | null
  buildings: Building[] | null
  /**
   * Confirmed unit deaths in the current tick, cleared at the next tick.
   * Omitted when there are none and in older snapshots. Clients must not infer
   * death from disappearance.
   *
   */
  unitDeaths?: UnitDeath[] | null
  /**
   * One entry per map gold mine, in row order, under rulesets with finite gold
   * mines. Omitted for other rulesets and in older snapshots. A mine with
   * `remaining: 0` is depleted and yields nothing.
   *
   */
  goldMines?: GoldMine[]
}

export interface GoldMine {
  position: Position
  /**
   * Gold the mine started with.
   */
  reserve: number
  /**
   * Gold left; an economy building on the mine draws its income from it.
   */
  remaining: number
}

export interface FactionState {
  factionId: string
  gold: number
  ownedUpgradeIds?: string[]
  /**
   * Position in a legacy `recruitmentPriorities` rotation.
   */
  recruitmentCursor: number
  goldEarned: number
  goldSpent: number
  goldLooted: number
  unitsStarted: number
  unitsRecruited: number
  unitsLost: number
  buildingsBuilt: number
  buildingsDestroyed: number
}

/**
 * `tracking` (the default when omitted) hits the chosen target wherever it is;
 * `position` aims at the target's hex at the start of the tick and misses if
 * nothing is there when the shot lands.
 *
 */
export type AttackMode = 'tracking' | 'position'

/**
 * Set for the tick in which the entity attacked; cleared with other per-tick actions.
 */
export type AttackOutcome = 'hit' | 'miss'

/**
 * Statistics are copied from the ruleset at recruitment, with upgrades applied.
 * The fields from `movementPath` onward describe what the unit did in the
 * current tick and are cleared at the next one.
 *
 */
export interface Unit {
  id: string
  factionId: string
  type: string
  position: Position
  health: number
  maxHealth: number
  attack: number
  defense: number
  speed: number
  movement: number
  range: number
  /**
   * @deprecated
   * Legacy value; does not limit visibility or targeting.
   */
  vision: number
  cost: number
  /**
   * First tick on which the unit can act.
   */
  readyAtTick: number
  class?: string
  minimumRange?: number
  /**
   * Prefers buildings over units when choosing targets.
   */
  buildingPriority?: boolean
  buildingDamageBonus?: number
  bonusAgainstClass?: string
  classDamageBonus?: number
  healAmount?: number
  /**
   * Treatment range; omitted means one hex for legacy healers.
   */
  healRange?: number
  scout?: boolean
  preferredTargetClass?: string
  /**
   * Defense ignored against units only.
   */
  armorPiercing?: number
  repairAmount?: number
  repairCost?: number
  /**
   * Remaining lifetime repair actions; omitted means zero in state snapshots.
   */
  repairCharges?: number
  attackMode?: AttackMode
  /**
   * The origin followed by each hex traversed this tick, ending at the destination.
   */
  movementPath?: Position[]
  movedFrom?: Position
  /**
   * Absent on a miss.
   */
  attackTargetId?: string
  /**
   * The impact hex for a `position` shot; the target's hex for a tracking attack.
   */
  attackTargetPosition?: Position
  attackOutcome?: AttackOutcome
  /**
   * Treatment or repair target.
   */
  healTargetId?: string
  healTargetPosition?: Position
}

/**
 * Castles, economy buildings, and the structures a ruleset defines. Only
 * attacking structures such as castles and defense towers carry `attack`, `range`, and the
 * per-tick action fields. Destroyed records can remain in snapshots for result/history
 * references; consumers should hide buildings whose health is zero or lower.
 *
 */
export interface Building {
  /**
   * Construction reach in hexes; older snapshots with zero or no range use 3.
   */
  buildRange?: number
  /**
   * Supported unit IDs for this production building. Current castles share the Barracks roster (vanguard, striker, pikeman); older snapshots may omit this field.
   */
  trains?: string[]
  production?: BuildingProduction
  /**
   * A ready head is waiting for a free adjacent traversable tile.
   */
  trainingBlocked?: boolean
  /**
   * Zero or one paid unit in continuous mode; up to twelve in historical batch mode.
   */
  trainingQueue?: TrainingOrder[]
  id: string
  factionId: string
  type: string
  position: Position
  health: number
  maxHealth: number
  defense: number
  /**
   * @deprecated
   * Legacy value; does not limit visibility or targeting.
   */
  vision: number
  cost: number
  income: number
  attack?: number
  range?: number
  /**
   * First tick on which the structure grants range, attacks or accepts training orders.
   */
  readyAtTick?: number
  attackTargetId?: string
  attackTargetPosition?: Position
  attackOutcome?: AttackOutcome
}

/**
 * AI-only repeating production setting. Off or selection changes preserve the paid unit. Absent on historical batch-mode buildings and on opponent buildings in faction-scoped views. The full spectator state retains both sides.
 */
export interface BuildingProduction {
  /**
   * An explicit AI selection or off order has been applied; scripted fallback preserves it.
   */
  configured?: boolean
  /**
   * Selected type; absent until configured.
   */
  unitType?: string
  /**
   * Start another unit whenever the current unit has deployed and gold permits.
   */
  enabled: boolean
  /**
   * Enabled with no paid unit and insufficient gold above reserveGold. Automatically retries each tick.
   */
  waitingForGold?: boolean
  /**
   * Enabled with no paid unit while the faction is at maximumUnitCount. Starts without charge once a unit slot frees.
   */
  waitingForUnitLimit?: boolean
  /**
   * Enabled with no paid unit because the selected type's requiresUpgradeId is not owned yet. Starts without charge once the unlock is bought.
   */
  waitingForUpgrade?: boolean
}

/**
 * Paid FIFO entry; only the head trains. Units act the tick after deployment.
 */
export interface TrainingOrder {
  unitType: string
  trainingTicks: number
  remainingTicks: number
  queuedAtTick: number
  /**
   * Counts toward unitsStarted when deployed.
   */
  opening?: boolean
}

export interface UnitDeath {
  id: string
  factionId: string
  type: string
  position: Position
}

export interface BattleResult {
  /**
   * Null for a draw.
   */
  winnerFactionId: string | null
  reason: string
  ticksRun: number
  factions: FactionStatistics[]
}

/**
 * One faction's after-action totals. `unitTypes`, `buildingTypes` and `upgrades`
 * are omitted when empty, and from results written before per-type statistics.
 * A type appears only after the faction fielded, built, lost or damaged one.
 *
 */
export interface FactionStatistics {
  factionId: string
  castleHealth: number
  unitsStarted: number
  unitsRecruited: number
  unitsLost: number
  unitsRemaining: number
  damageDealt: number
  damageTaken: number
  attackTicks: number
  defendTicks: number
  goldEarned: number
  goldSpent: number
  goldLooted: number
  buildingsConstructed: number
  buildingsDestroyed: number
  unitTypes?: UnitTypeStatistics[]
  buildingTypes?: BuildingTypeStatistics[]
  /**
   * Purchases in order, each at the tick it was bought.
   */
  upgrades?: {
    upgradeId: string
    tick: number
  }[]
}

/**
 * `kills` and `buildingsDestroyed` (castle included) count destroying blows.
 * `healthRestored` is healing by support units or repairs by engineers.
 * `goldSpent` is the price paid to queue the type, excluding repair costs.
 *
 */
export interface UnitTypeStatistics {
  unitType: string
  /**
   * Opening or starting units.
   */
  started: number
  recruited: number
  lost: number
  kills: number
  buildingsDestroyed: number
  damageDealt: number
  damageTaken: number
  healthRestored: number
  goldSpent: number
}

/**
 * `kills` counts enemy units destroyed by the building's own attacks. The castle
 * appears when it took damage; it is never constructed.
 *
 */
export interface BuildingTypeStatistics {
  buildingType: string
  constructed: number
  lost: number
  kills: number
  damageDealt: number
  damageTaken: number
  goldSpent: number
}

/**
 * Players and Guests receive the same shape without `scenarioDigest` and
 * `errorCode`.
 *
 */
export interface Battle {
  id: string
  ownerId: string
  ownerName?: OwnerName
  scenarioId: string
  scenarioDigest?: string
  requestedTicks: number
  currentTick: number
  /**
   * Engine tick interval in milliseconds for a paced battle. Buffered playback uses this interval at 1×. Omitted when the engine runs without inter-tick waits.
   */
  tickDurationMs?: number
  /**
   * Display interval in milliseconds for a battle staged with Forward Planning. Omitted in Normal mode.
   */
  spectatorTickMs?: number
  /**
   * Per-faction unit cap from the battle's ruleset snapshot (`maximumUnitCount`),
   * counting living units plus paid units in training. Omitted when unlimited.
   *
   */
  maximumUnits?: number
  /**
   * True when the battle's ruleset snapshot closes construction where faction
   * territories overlap (`buildings.contestedTerritory`). Omitted otherwise.
   *
   */
  contestedTerritory?: boolean
  /**
   * The next strategy/construction/upgrade window, derived by the engine from
   * the battle's scenario snapshot and current state. `null` when the battle
   * is not queued or running, or when no window remains before
   * `requestedTicks`.
   *
   */
  production: ProductionSchedule | null
  status: BattleStatus
  paused: boolean
  /**
   * `0` until a worker first admits the battle, then 1 or higher.
   */
  attempt: number
  participants: {
    id: string
    name: string
    background?: string
    doctrine?: string
    controller: Controller
  }[]
  result: BattleResult | null
  map: BattleMap
  state: BattleState
  errorCode?: string
  errorMessage?: string
  /**
   * Present only for a league battle.
   */
  league?: BattleLeague
}

export interface BattleLeague {
  id: string
  name: string
  fixtureId: string
  stage: LeagueStage
  /**
   * Group-stage fixtures only.
   */
  group?: 'A' | 'B' | 'C' | 'D'
  round: number
  tie: number
  match?: LeagueMatch
}

/**
 * A group fixture's match in its dual tournament, absent for knockout fixtures:
 * round 1 holds the two `opening` matches, round 2 the `winners` (tie 1) and
 * `losers` (tie 2) matches, and round 3 the `decider`.
 *
 */
export type LeagueMatch = 'opening' | 'winners' | 'losers' | 'decider'

export type LeagueStage = 'group' | 'quarterfinal' | 'semifinal' | 'final'

export interface CreateLeagueRequest {
  /**
   * Client-generated; see the idempotency rules.
   */
  id: string
  name: string
  /**
   * One to five distinct maps. Matches rotate through them, each group's five in turn and then the knockout ties.
   */
  scenarioIds: string[]
  /**
   * At most every chosen scenario's `maximumTicks`.
   */
  tickCount: number
  /**
   * As for battle creation.
   */
  tickDuration?: string | null
  /**
   * As for battle creation.
   */
  decisionIntervalTicks?: number | null
  /**
   * 8 or 16 entrants, four per group. Entry order seeds each group's opening matches and is the final tiebreak.
   */
  entrants: {
    factionId: string
    group: 'A' | 'B' | 'C' | 'D'
    controller: ControllerSelection
  }[]
}

/**
 * Who plays a faction, as requested.
 */
export type ControllerSelection =
  | {
      type: 'scripted'
    }
  | {
      type: 'model'
      profileId: string
      /**
       * Operator-allowlisted model; omission selects the model the model-profile list names in `modelLabel` for the caller's role.
       */
      modelIdentifier?: string
      /**
       * Supported effort for the selected model; omission uses the configured option default or provider default.
       */
      reasoningEffort?: string
    }

export interface LeagueProgress {
  /**
   * Fixtures that will play no further battles: completed, forfeited, void or cancelled.
   */
  settled: number
  /**
   * Fixtures the league plays when nothing is cancelled, 13 or 27.
   */
  total: number
}

export interface LeagueSummary {
  id: string
  ownerId: string
  name: string
  status: 'running' | 'completed' | 'cancelled'
  groupCount: 2 | 4
  entrantCount: 8 | 16
  champion: {
    entrant: number
    factionName: string
  } | null
  progress: LeagueProgress
  rulesVersions: LeagueRulesVersions
  createdAt: string
  completedAt: string | null
}

/**
 * The rules versions of the fixtures' battles, newest first; empty before the
 * first battle starts.
 *
 */
export type LeagueRulesVersions = string[]

/**
 * Entrants are referred to by their `index`.
 */
export interface League {
  id: string
  ownerId: string
  name: string
  status: 'running' | 'completed' | 'cancelled'
  groupCount: 2 | 4
  settings: {
    scenarioIds: string[]
    tickCount: number
    tickDuration?: string
    decisionIntervalTicks?: number
  }
  /**
   * The champion's entrant index once the final settles.
   */
  champion: number | null
  progress: LeagueProgress
  rulesVersions: LeagueRulesVersions
  entrants: {
    index: number
    group: 'A' | 'B' | 'C' | 'D'
    factionId: string
    /**
     * Copied when the league was created.
     */
    factionName: string
    controller: Controller
    /**
     * True after two group losses or a knockout loss.
     */
    eliminated: boolean
    /**
     * Null unless an Admin disqualified the entrant.
     */
    disqualification: {
      at: string
      /**
       * The Admin's user ID.
       */
      by: string
      /**
       * Empty when none was given.
       */
      reason: string
    } | null
  }[]
  /**
   * Each group's records, ordered by wins, then fewer losses, then entry
   * order, which is also the order of their placements.
   *
   */
  groups: {
    group: 'A' | 'B' | 'C' | 'D'
    standings: LeagueStanding[]
  }[]
  /**
   * Ties in stage order, each one match. `winner` is null until the match is
   * completed, void or forfeited.
   *
   */
  knockout: {
    stage: LeagueStage
    tie: number
    /**
     * Takes the first spawn side.
     */
    homeEntrant: number
    awayEntrant: number
    winner: number | null
  }[]
  fixtures: LeagueFixture[]
  createdAt: string
  completedAt: string | null
}

export interface LeagueStanding {
  entrant: number
  /**
   * Null until the group decides it.
   */
  placement: number | null
  /**
   * Matches won, including by tiebreak.
   */
  won: number
  lost: number
}

/**
 * One match, played as one battle; the home entrant, chosen by a coin flip,
 * takes the first spawn side. A failed or stopped battle is retried once with a
 * new battle, then the fixture is void. A match a disqualified entrant was
 * playing or reaches later is `forfeited`, with or without a battle.
 *
 */
export interface LeagueFixture {
  id: string
  /**
   * Play order.
   */
  sequence: number
  stage: LeagueStage
  group?: 'A' | 'B' | 'C' | 'D'
  round: number
  tie: number
  match?: LeagueMatch
  homeEntrant: number
  awayEntrant: number
  scenarioId: string
  status: 'pending' | 'running' | 'completed' | 'void' | 'cancelled' | 'forfeited'
  attempts: number
  battleId: string | null
  /**
   * Present while the fixture is running and its battle exists.
   */
  battleProgress?: {
    currentTick: number
    requestedTicks: number
  }
  /**
   * Present once the fixture completed.
   */
  result?: {
    /**
     * The battle's winner; null for a draw.
     */
    winner: number | null
    reason: string
  }
  /**
   * Present once forfeited, naming the disqualified side; with `both`, the higher seed wins.
   */
  forfeit?: 'home' | 'away' | 'both'
  /**
   * The match winner once the fixture is completed, void or forfeited, by the league tiebreak where the battle had none; null before.
   */
  winner: number | null
}

/**
 * A model controller, or `{type: scripted}`.
 */
export interface AnalyticsController {
  type: 'scripted' | 'model'
  profileId?: string
  provider?: string
  runtime?: string
  modelIdentifier?: string
  reasoningEffort?: string
}

export interface EloHistory {
  controllers: AnalyticsController[]
  /**
   * Battles between identical controllers.
   */
  selfPlay: number
  /**
   * Remaining battles omitted because of a fallback.
   */
  excludedForFallback: number
  matches: {
    battleId: string
    rulesVersion: string
    fallback: boolean
    /**
     * First side's result (loss, draw, win).
     */
    score: 0 | 0.5 | 1
    /**
     * Ratings in spawn order.
     *
     * @minItems 2
     * @maxItems 2
     */
    sides: [
      {
        /**
         * Zero-based index into this response's controllers.
         */
        controller: number
        before: number
        after: number
      },
      {
        /**
         * Zero-based index into this response's controllers.
         */
        controller: number
        before: number
        after: number
      },
    ]
  }[]
}

/**
 * Win record. `winRate` counts draws as non-wins; `winRateLow` and
 * `winRateHigh` bound it with the 95% Wilson score interval.
 *
 */
export interface AnalyticsOutcome {
  battles: number
  wins: number
  draws: number
  losses: number
  /**
   * Wins by destroying the enemy castle.
   */
  castleWins: number
  winRate: number
  winRateLow: number
  winRateHigh: number
  meanTicksToWin: number | null
}

export interface AnalyticsReport {
  /**
   * The rules version covered; null for every version.
   */
  rulesVersion: string | null
  truncated: boolean
  excludedForFallback: number
  battles: number
  battlesWithFallback: number
  /**
   * Sides whose results carry per-type statistics.
   */
  sidesWithUnitStats: number
  /**
   * One entry per controller, best win rate first; a mirror match counts once per side.
   */
  models: (AnalyticsOutcome & {
    controller: AnalyticsController
    /**
     * Model decisions in the battles' final attempts.
     */
    decisions: number
    fallbackRate: number
    invalidPlanRate: number
    meanDecisionLatencyMs: number | null
    tokensPerBattle: {
      input: number
      cachedInput: number
      output: number
    }
  })[]
  factions: (AnalyticsOutcome & {
    factionId: string
    factionName: string
  })[]
  /**
   * Each pair of different controllers, both ways round.
   */
  headToHead: {
    controller: AnalyticsController
    opponent: AnalyticsController
    battles: number
    wins: number
    draws: number
    losses: number
  }[]
  units: {
    unitType: string
    fielded: number
    recruited: number
    lost: number
    kills: number
    buildingsDestroyed: number
    damageDealt: number
    damageTaken: number
    healthRestored: number
    goldSpent: number
    killsPerLoss: number | null
    damagePerGold: number | null
    /**
     * Share of all units recruited by winning sides.
     */
    shareInWins: number
    /**
     * Share of all units recruited by losing sides.
     */
    shareInLosses: number
  }[]
  unitsByModel: {
    controller: AnalyticsController
    unitType: string
    recruited: number
    /**
     * Share of the controller's recruited units.
     */
    armyShare: number
  }[]
  upgrades: {
    upgradeId: string
    purchases: number
    purchaseRate: number
    meanPurchaseTick: number
    winRateWhenPurchased: number | null
    /**
     * Null when every side bought it.
     */
    winRateWhenNot: number | null
  }[]
  maps: {
    scenarioId: string
    battles: number
    draws: number
    drawRate: number
    meanTicks: number
    /**
     * Spawn side 0 then side 1.
     *
     * @minItems 2
     * @maxItems 2
     */
    sides: [
      {
        wins: number
        winRate: number
      },
      {
        wins: number
        winRate: number
      },
    ]
  }[]
}

/**
 * Construction/upgrades happen at decision windows. Continuous-mode buildings
 * purchase and train units between windows; legacy mode purchases at windows. `opening` marks the one-time opening purchase before tick 1
 * (`nextTick` is then `0`); otherwise `nextTick` is the tick whose
 * transition runs the next regular window.
 *
 */
export interface ProductionSchedule {
  nextTick: number
  opening: boolean
}

export interface BattleView {
  map: BattleMap
  state: BattleState
  /**
   * @deprecated
   * Every map coordinate; current battles have full visibility.
   */
  visiblePositions: Position[]
}

export interface BattleSummary {
  id: string
  ownerName?: OwnerName
  scenarioId: string
  /**
   * The rules version the battle's scenario was frozen with.
   */
  rulesVersion: string
  participants: {
    id: string
    name: string
    controller: Controller
  }[]
  status: BattleStatus
  paused: boolean
  requestedTicks: number
  currentTick: number
  createdAt: string
  startedAt: string | null
  completedAt: string | null
  /**
   * Only a completed battle with an outcome and no winner is a draw.
   */
  outcome: {
    winnerFactionId: string | null
    reason: string
  } | null
}

/**
 * `limited` is false for an Admin, whose battles skip the allowances; the limit
 * fields are then omitted. Unfinished battles are queued, running or paused.
 *
 */
export interface BattleAllowance {
  limited: boolean
  /**
   * Battles the caller started since 00:00 UTC.
   */
  startedToday: number
  dailyLimit?: number
  /**
   * The caller's unfinished battles.
   */
  unfinished: number
  unfinishedLimit?: number
  /**
   * Unfinished battles of every owner, including Admin battles.
   */
  serviceUnfinished: number
  serviceUnfinishedLimit?: number
  /**
   * The next 00:00 UTC, when `startedToday` restarts.
   */
  resetAt: string
}

export interface RulesVersions {
  /**
   * The rules version new battles use; empty when no scenario is configured.
   */
  current: string
  /**
   * Every rules version a battle recorded, and `current`, newest first.
   */
  versions: string[]
}

export interface BattleHistoryPage {
  battles: BattleSummary[]
  /**
   * Opaque; null when no more rows exist.
   */
  nextCursor: string | null
}

/**
 * `data` depends on `type`. Players receive every event with an empty `data`
 * object; Testers and Admins receive the payloads below. Positions are
 * `{x, y}` objects.
 *
 * | `type` | `data` fields |
 * | --- | --- |
 * | `battle_started` | `battleId`, `scenarioId`, `rulesVersion`, `rulesetId`, `maximumTicks` |
 * | `plan_applied` | `factionId`, `name`, `targetTick`, and `source` after the opening |
 * | `tactic_selected` | `factionId`, `tactic`, `planName`, `source` |
 * | `opening_completed` | none |
 * | `income_collected` | `factionId`, `amount`, `balance` |
 * | `unit_repaired` | `factionId`, `engineerId`, `targetId`, `amount`, `cost`, `balance`, `remainingHealth`, `repairCharges` |
 * | `upgrade_purchased` | `factionId`, `upgradeId`, `cost`, `balance`; leveled entries also include `track`, `level`, `attackBonus`, `defenseBonus`, `economyIncomeBonus` (incremental effects) |
 * | `building_constructed` | `factionId`, `buildingId`, `buildingType`, `position`, `cost` |
 * | `unit_queued` | `factionId`, `sourceBuildingId`, `unitType`, `trainingTicks`, `cost`; charged once at enqueue |
 * | `unit_recruited` | `factionId`, `unitId`, `unitType`, `position`, `readyAtTick`, `cost`, and `sourceBuildingId`; `cost` is informational unit value for compatibility, not a new expense; count only `unit_queued.cost` for recruitment spending |
 * | `production_skipped` | `factionId`, `kind` (`upgrades`, `construction` or `recruitment`), `reason`, plus `upgradeId` or `position` where relevant; reasons include `prerequisite_required`, `exclusive_choice_owned`, `reserve_required`, `queue_full`, `source_unavailable`, `unit_not_trainable`, `invalid_terrain`, `outside_build_range`, `contested_territory`, `building_too_close`, `site_occupied` and `maximum_reached` |
 * | `unit_moved` | `factionId`, `unitId`, `from`, `to` |
 * | `unit_attacked`, `building_attacked` | `attackerId`, `targetId`, `targetType`, `damage`, `remainingHealth`, `attackMode`, `outcome: hit`, `impactPosition` |
 * | `unit_attack_missed` | `attackerId`, `attackMode: position`, `outcome: miss`, `impactPosition` |
 * | `unit_healed` | `factionId`, `healerId`, `targetId`, `amount` (health actually restored), `remainingHealth` |
 * | `unit_destroyed` | `unitId`, `unitType`, `factionId`, and the destroying blow's `killerId`, `killerType` (unit or building type) and `killerFactionId`; older events carry only `unitId` and `factionId` |
 * | `building_destroyed` | `buildingId`, `factionId`, `buildingType`, `killerId`, `killerType`, `killerFactionId` |
 * | `castle_destroyed` | `castleId`, `factionId`, `destroyedByFactionId`, `killerId`, `killerType`, `killerFactionId` |
 * | `loot_collected` | `factionId`, `sourceId`, `amount`, `balance` |
 * | `tick_completed` | `tick` |
 * | `battle_completed` | `winnerFactionId` (null for a draw), `reason` (`castle_destroyed` or `tick_limit`), `ticksRun` |
 *
 */
export interface BattleEvent {
  attempt: number
  sequence: number
  tick: number
  type: string
  data: {
    [k: string]: unknown
  }
  createdAt: string
}

export interface BattleEventPage {
  attempt: number
  events: BattleEvent[]
  nextCursor: number | null
}

/**
 * An engine event with the same `type` and `data` contract as `BattleEvent`;
 * Players receive an empty `data` object.
 *
 */
export interface ReplayEvent {
  sequence: number
  tick: number
  type: string
  data: {
    [k: string]: unknown
  }
}

export interface ReplayFrame {
  tick: number
  state: BattleState
  /**
   * The events this tick produced, ordered by sequence.
   */
  events: ReplayEvent[]
}

export interface SpectatorFrames {
  battleId: string
  attempt: number
  states: BattleState[]
}

export interface BattleReplay {
  battleId: string
  /**
   * The final attempt being replayed.
   */
  attempt: number
  finalTick: number
  /**
   * The checkpoint tick that starts the segment.
   */
  fromTick: number
  toTick: number
  /**
   * The first tick of the next segment; null after `finalTick`.
   */
  nextTick: number | null
  /**
   * One frame per tick from `fromTick` to `toTick`.
   */
  frames: ReplayFrame[]
}

export interface Usage {
  inputTokens?: number
  outputTokens?: number
  requests?: number
  cachedInputTokens?: number | null
  cacheWriteInputTokens?: number | null
  reasoningOutputTokens?: number | null
  modelCalls?: number | null
  cliInvocations?: number
  scope?: string
  tokensReported?: boolean
}

/**
 * Players receive only `requestId`, `factionId`, `targetTick`, `status`,
 * `controllerType`, `resolvedPlan`, `createdAt` and `resolvedAt`; Testers and
 * Admins always receive `usage`.
 *
 */
export interface DecisionHistory {
  requestId: string
  factionId: string
  targetTick: number
  status: 'pending' | 'running' | 'accepted' | 'fallback' | 'failed'
  controllerType: 'scripted' | 'model'
  profileId?: string
  provider?: string
  runtime?: string
  modelIdentifier?: string
  /**
   * Model the provider reported running, such as the full ID behind a Claude Code alias; omitted when the provider names none.
   */
  resolvedModel?: string
  reasoningEffort?: string
  fallbackSource?: string
  errorCategory?: string
  resolvedPlan?: StrategyPlan
  usage?: Usage
  traceUrl?: string
  createdAt: string
  resolvedAt?: string
  /**
   * Latest claim; absent for historical or never-claimed decisions.
   */
  claimedAt?: string
  contextServedAt?: string
  /**
   * Gateway receipt of worker completion, separate from plan acceptance.
   */
  runnerCompletedAt?: string
  /**
   * How the decision received its context; omitted for historical records without this metadata.
   */
  contextDelivery?: 'tool' | 'prefetch'
  /**
   * OS process creation only; does not measure CLI readiness.
   */
  cliProcessStartMs?: number
}

/**
 * The plan the engine applied, from the model, the scripted controller, or a
 * fallback. Optional order fields distinguish an explicit empty array (do
 * nothing) from omission (legacy behavior).
 *
 */
export interface StrategyPlan {
  name: string
  rationale?: string
  /**
   * Action kind to weight, where 1000 is 1x; an omitted or 0 weight counts as 1000.
   */
  actionWeights?: {
    [k: string]: number
  }
  targetBonuses?: {
    [k: string]: number
  }
  reserveGold?: number
  spendOrder?: string[]
  /**
   * Ordered unique purchase IDs. Prerequisites must be owned or ordered earlier; already owned levels are skipped free. exclusiveGroup permits one choice per battle.
   */
  upgradeOrders?: string[]
  /**
   * At most eight typed orders. Omit to keep legacy `constructionPriorities`;
   * supplying both typed orders and nonempty legacy priorities is rejected.
   *
   */
  constructionOrders?: {
    buildingType: string
    position: Position
  }[]
  /**
   * Persistent continuous-mode selections. Opening requires an explicit array. Omitted/empty orders leave existing settings unchanged. Each source must be active, owned and support unitType. Disabling preserves the paid unit; unitType may be omitted only when disabled.
   */
  productionOrders?: {
    buildingId: string
    unitType?: string
    enabled: boolean
  }[]
  /**
   * Legacy batch mode only (continuousProduction absent/false). Executed in order. At most six units in total across all orders; omit to
   * keep legacy `recruitmentPriorities`.
   *
   */
  recruitmentOrders?: {
    unitType: string
    count: number
    /**
     * An active owned source whose trains list includes the unit. Omit to select a compatible source with queue space nearest the enemy castle. Current castles train Vanguard, Striker and Pikeman. If no compatible source has queue space, implicit orders report source_unavailable; a named full source reports queue_full.
     */
    sourceBuildingId?: string
  }[]
  /**
   * Legacy coordinate-only economy construction.
   */
  constructionPriorities?: Position[]
  /**
   * Legacy unit rotation.
   */
  recruitmentPriorities?: string[]
}

export interface SavedDecisionContext {
  requestId: string
  battleId: string
  factionId: string
  attempt: number
  targetTick: number
  observationTick: number
  /**
   * Null for legacy records without a saved observation.
   */
  context: DecisionObservation | null
  /**
   * Optional. The current agent projection, reconstructed from the saved
   * observation; not a recording of the original model input.
   *
   */
  initialContext?: {
    [k: string]: unknown
  }
  /**
   * Optional. The frozen unit reference the model could look up for this
   * decision; not a record of lookups it made.
   *
   */
  availableUnitDetails?: {
    [k: string]: unknown
  }
}

/**
 * What the faction could see and do when its decision was requested.
 */
export interface DecisionObservation {
  factionName?: string
  background?: string
  doctrine?: string
  opening: boolean
  ownedUpgradeIds: string[] | null
  /**
   * An absent current count is zero; an absent maximum is unlimited.
   */
  economy: {
    gold: number
    projectedIncome: number
    economyBuildingCost: number
    economyBuildingIncome: number
    currentEconomyBuildings: number
    maximumEconomyBuildings?: number
    currentBuildings?: number
    maximumBuildings?: number
    currentUnits?: number
    maximumUnits?: number
  }
  view: BattleView
  /**
   * The choices open to the faction. Besides the listed fields, building and upgrade choices with their rules.
   */
  legal: {
    actionKinds: string[] | null
    units:
      | {
          id: string
          cost: number
          [k: string]: unknown
        }[]
      | null
    economySites: Position[] | null
    [k: string]: unknown
  }
  activePlan: StrategyPlan
  /**
   * The faction's earlier decisions and their outcomes, frozen with the observation.
   */
  memory?: {
    [k: string]: unknown
  }[]
  /**
   * The identity of the rules reference frozen with the decision (`rulesetId`,
   * `rulesetVersion`, `digest`) and, when one was selected, the `mechanics` text.
   * Omitted when the decision has no reference.
   *
   */
  knowledge?: {
    [k: string]: unknown
  }
}

export interface GenerationInput {
  name: string
  doctrine: string
  background: string
}

export interface CreateGenerationRequest {
  name: string
  doctrine: string
  /**
   * Optional inspiration.
   */
  background?: string
  /**
   * Client-generated. A repeat with the same input replays the original job.
   * Must not be blank and must be at most 200 bytes (UTF-8); otherwise the
   * request returns `400 invalid_request`.
   *
   */
  idempotencyKey: string
}

export interface GenerationOptions {
  available: boolean
  modelLabel: string
  reason?: string
  remaining: number
  resetAt: string
  retryAt: string
  activeJobId?: string
}

/**
 * A succeeded job is an editable draft, not a saved faction. Players receive only
 * `id`, `status`, `background`, `modelLabel`, `createdAt`, and `expiresAt`; the
 * remaining fields are returned to Testers and Admins.
 *
 */
export interface GenerationJob {
  id: string
  input?: GenerationInput
  profileId?: string
  modelLabel: string
  promptVersion?: string
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'expired'
  background: string
  errorCategory?: string
  createdAt: string
  startedAt?: string
  finishedAt?: string
  expiresAt: string
  executionTimeoutSeconds?: number
}

export interface AccessPolicy {
  /**
   * Each configured provider mapped to an enabled flag.
   */
  providers: {
    [k: string]: boolean
  }
  /**
   * Every configured profile. An empty `allowedRoles` denies everyone.
   */
  profiles: {
    [k: string]: {
      enabled: boolean
      allowedRoles: Role[]
      /**
       * Roles for individual model options, keyed by option `id`. Each list is
       * a subset of the profile's `allowedRoles`, and an empty list denies
       * everyone. A model without an entry allows every role the profile
       * allows.
       *
       */
      models?: {
        [k: string]: {
          allowedRoles: Role[]
        }
      }
    }
  }
}

export interface ModelAccessSettings {
  /**
   * Optimistic-concurrency token; a stale value returns `409`.
   */
  version: number
  policy: AccessPolicy
}

export interface ModelAccessView {
  version: number
  policy: AccessPolicy
  models: ModelProfile[]
}

/**
 * Active only when `desiredAccess` is true and `version` equals `syncedVersion`.
 */
export interface Member {
  id: string
  email: string
  role: MemberRole
  desiredAccess: boolean
  version: number
  syncedVersion: number
  updatedAt: string
}

/**
 * The role a managed member holds. Admin is never managed here.
 */
export type MemberRole = 'player' | 'tester'

export interface LogoutResponse {
  logoutUrl: '/cdn-cgi/access/logout'
}

export interface SetDisplayNameRequest {
  /**
   * Trimmed before it is checked.
   */
  displayName: string
}

export interface SetDisplayNameResponse {
  displayName: DisplayName
}

export interface ListFactionsResponse {
  factions: Faction[]
  /**
   * `null` on the last page.
   */
  nextCursor: string | null
}

export interface ListFactionRulesetsResponse {
  rulesets: Ruleset[]
}

export interface ListScenariosResponse {
  scenarios: ScenarioSummary[]
}

export interface ListModelProfilesResponse {
  profiles: ModelProfile[]
}

export interface CreateBattleResponse {
  id: string
  status: BattleStatus
}

export interface ListBattleDecisionsResponse {
  decisions: DecisionHistory[]
}

export interface ListLeaguesResponse {
  leagues: LeagueSummary[]
  scheduling: {
    /**
     * Battles the engine runs at once (`engine.concurrency`).
     */
    battleSlots: number
    /**
     * CLI model executions allowed at once (`runtime_policy.cli_concurrency`), shared by the CLI model sides of league battles.
     */
    cliSlots: number
  }
}

export interface DisqualifyLeagueEntrantRequest {
  /**
   * Optional; stored trimmed.
   */
  reason?: string
}

export interface ListMembersResponse {
  members: Member[]
  /**
   * Sanitized group-level synchronization failure.
   */
  syncError: string
  gameUrl: string
}

export interface GrantMemberRequest {
  email: string
  role?: MemberRole
}
