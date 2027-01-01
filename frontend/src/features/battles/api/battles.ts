// Defines battle API payloads and requests for scenarios, model profiles, battle
// creation/history, live state, events, replays, decisions, and controls.

import type {
  Battle,
  BattleAllowance,
  BattleEventPage,
  BattleHistoryPage,
  BattleReplay,
  CreateBattleRequest,
  CreateBattleResponse,
  DecisionHistory,
  FactionStatistics,
  ListBattleDecisionsResponse,
  ListModelProfilesResponse,
  ListScenariosResponse,
  ModelProfile,
  RulesVersions,
  SavedDecisionContext,
  ScenarioSummary,
  SpectatorFrames,
} from '../../../shared/api/generated'
import { createApiClient } from '../../../shared/api/request'

export type {
  BattleAllowance,
  BattleEvent,
  BattleEventPage,
  BattleHistoryPage,
  BattleLeague,
  BattleMap,
  BattleReplay,
  BattleResult,
  BattleState,
  BattleStatus,
  BattleSummary,
  BattleView,
  Building as BattleBuilding,
  BuildingTypeStatistics,
  Battle,
  Controller as BattleController,
  CreateBattleRequest as CreateBattleInput,
  DecisionHistory,
  FactionState as BattleFactionState,
  FactionStatistics,
  GoldMine,
  Position as HexPosition,
  ProductionSchedule,
  ReplayEvent,
  ReplayFrame,
  RulesVersions,
  SavedDecisionContext,
  ScenarioSummary,
  Unit as BattleUnit,
  UnitTypeStatistics,
  Usage,
} from '../../../shared/api/generated'
/** A battle as the page shows it. Playback that lags behind the engine has no next spending point. */
export type BattleRun = Omit<Battle, 'production'> & Partial<Pick<Battle, 'production'>>
export type BattleParticipant = Battle['participants'][number]
export type BattleParticipantInput = CreateBattleRequest['participants'][number]
export type UpgradePurchase = NonNullable<FactionStatistics['upgrades']>[number]

export async function getDecisionContext(
  id: string,
  requestId: string,
  attempt: number,
  signal?: AbortSignal,
): Promise<SavedDecisionContext> {
  const response = await battlefieldFetch(
    `/v1/battles/${encodeURIComponent(id)}/decisions/${encodeURIComponent(requestId)}/context?attempt=${attempt}`,
    { signal },
  )
  if (response.ok) return (await response.json()) as SavedDecisionContext
  if (response.status === 404) throw new BattleApiError('Saved context is unavailable for this decision.', 404)
  throw new BattleApiError('Decision context could not be loaded.', response.status)
}

export class BattleApiError extends Error {
  constructor(
    message: string,
    public readonly status?: number,
  ) {
    super(message)
    this.name = 'BattleApiError'
  }
}

const battlefieldFetch = createApiClient(BattleApiError)

export async function listScenarios(signal?: AbortSignal): Promise<ScenarioSummary[]> {
  const response = await battlefieldFetch('/v1/scenarios', { signal })
  if (!response.ok) {
    throw new BattleApiError('Battle scenarios could not be loaded.', response.status)
  }
  const body = (await response.json()) as ListScenariosResponse
  return body.scenarios
}

export async function listModelProfiles(signal?: AbortSignal): Promise<ModelProfile[]> {
  const response = await battlefieldFetch('/v1/model-profiles', { signal })
  if (!response.ok) throw new BattleApiError('Model profiles could not be loaded.', response.status)
  const body = (await response.json()) as ListModelProfilesResponse
  return body.profiles
}

export async function getBattleAllowance(signal?: AbortSignal): Promise<BattleAllowance> {
  const response = await battlefieldFetch('/v1/battles/allowance', { signal })
  if (!response.ok) throw new BattleApiError('Battle allowance could not be loaded.', response.status)
  return (await response.json()) as BattleAllowance
}

export async function createBattle(input: CreateBattleRequest): Promise<CreateBattleResponse> {
  const response = await battlefieldFetch('/v1/battles', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (response.ok) {
    return (await response.json()) as CreateBattleResponse
  }
  if (response.status === 409) {
    throw new BattleApiError('That battle identifier already exists. Generate a new one and try again.', 409)
  }
  if (response.status === 404) {
    throw new BattleApiError('A selected faction or scenario no longer exists. Reload the deployment data.', 404)
  }
  if (response.status === 400) {
    throw new BattleApiError('The battle configuration was rejected. Review the factions and tick limit.', 400)
  }
  if (response.status === 422) {
    throw new BattleApiError('Both factions must use the scenario ruleset.', 422)
  }
  if (response.status === 429) {
    throw new BattleApiError(
      'Battle allowance reached. Queued, running, and paused battles count toward active limits. Check Battle history to resume or stop an unfinished battle, or try later if the daily allowance has been used.',
      429,
    )
  }
  throw new BattleApiError('The battle could not be queued. Please try again.', response.status)
}

export async function getBattle(id: string, signal?: AbortSignal): Promise<Battle> {
  const response = await battlefieldFetch(`/v1/battles/${encodeURIComponent(id)}`, { signal })
  if (response.ok) return (await response.json()) as Battle
  if (response.status === 404) {
    throw new BattleApiError('This battle could not be found.', 404)
  }
  throw new BattleApiError('Battle status could not be loaded.', response.status)
}

async function controlBattle(id: string, action: 'stop' | 'pause' | 'resume'): Promise<Battle> {
  const response = await battlefieldFetch(`/v1/battles/${encodeURIComponent(id)}/${action}`, { method: 'POST' })
  if (response.ok) return (await response.json()) as Battle
  if (response.status === 404) throw new BattleApiError('This battle could not be found.', 404)
  if (response.status === 409) throw new BattleApiError('This battle has already ended.', 409)
  if (response.status === 400) throw new BattleApiError('That battle identifier is invalid.', 400)
  const outcome = { stop: 'stopped', pause: 'paused', resume: 'resumed' }[action]
  throw new BattleApiError(`The battle could not be ${outcome}.`, response.status)
}

export function stopBattle(id: string): Promise<Battle> {
  return controlBattle(id, 'stop')
}

export function pauseBattle(id: string): Promise<Battle> {
  return controlBattle(id, 'pause')
}

export function resumeBattle(id: string): Promise<Battle> {
  return controlBattle(id, 'resume')
}

export async function listBattleEvents(
  id: string,
  options: { attempt: number; after?: number; limit?: number; latest?: boolean },
  signal?: AbortSignal,
): Promise<BattleEventPage> {
  const query = new URLSearchParams({
    attempt: String(options.attempt),
    after: String(options.after ?? 0),
    limit: String(options.limit ?? 50),
  })
  if (options.latest) query.set('latest', 'true')
  const response = await battlefieldFetch(`/v1/battles/${encodeURIComponent(id)}/events?${query.toString()}`, {
    signal,
  })
  if (response.ok) return (await response.json()) as BattleEventPage
  if (response.status === 404) throw new BattleApiError('This battle could not be found.', 404)
  if (response.status === 400) throw new BattleApiError('That battle attempt or event cursor is invalid.', 400)
  throw new BattleApiError('Battle events could not be loaded.', response.status)
}

export async function getSpectatorFrames(id: string, attempt: number, fromTick: number, signal: AbortSignal) {
  const query = new URLSearchParams({ attempt: String(attempt), fromTick: String(fromTick) })
  const response = await battlefieldFetch(`/v1/battles/${encodeURIComponent(id)}/spectator?${query}`, { signal })
  if (!response.ok) throw new BattleApiError('Spectator frames unavailable.', response.status)
  return (await response.json()) as SpectatorFrames
}

export async function getBattleReplay(id: string, tick: number, signal?: AbortSignal): Promise<BattleReplay> {
  const response = await battlefieldFetch(`/v1/battles/${encodeURIComponent(id)}/replay?tick=${tick}`, { signal })
  if (response.ok) return (await response.json()) as BattleReplay
  if (response.status === 409)
    throw new BattleApiError(
      'No replay was recorded for this part of the battle. Battles that finished before replays were added cannot be replayed.',
      409,
    )
  if (response.status === 404) throw new BattleApiError('This battle could not be found.', 404)
  throw new BattleApiError('The battle replay could not be loaded.', response.status)
}

export async function listDecisionHistory(
  id: string,
  attempt: number,
  signal?: AbortSignal,
): Promise<DecisionHistory[]> {
  if (attempt < 1) return []
  const response = await battlefieldFetch(`/v1/battles/${encodeURIComponent(id)}/decisions?attempt=${attempt}`, {
    signal,
  })
  if (!response.ok) throw new BattleApiError('Decision history could not be loaded.', response.status)
  return ((await response.json()) as ListBattleDecisionsResponse).decisions
}

export async function listBattles(
  query: { status?: string; rulesVersion?: string; cursor?: string; limit?: number },
  signal?: AbortSignal,
): Promise<BattleHistoryPage> {
  const params = new URLSearchParams()
  if (query.status) params.set('status', query.status)
  if (query.rulesVersion) params.set('rulesVersion', query.rulesVersion)
  if (query.cursor) params.set('cursor', query.cursor)
  params.set('limit', String(query.limit ?? 25))
  const response = await battlefieldFetch(`/v1/battles?${params}`, { signal })
  if (!response.ok)
    throw new BattleApiError(
      response.status === 400 ? 'That battle history query is invalid.' : 'Battle history could not be loaded.',
      response.status,
    )
  return (await response.json()) as BattleHistoryPage
}

export async function listRulesVersions(signal?: AbortSignal): Promise<RulesVersions> {
  const response = await battlefieldFetch('/v1/battles/rules-versions', { signal })
  if (!response.ok) throw new BattleApiError('Rules versions could not be loaded.', response.status)
  return (await response.json()) as RulesVersions
}
