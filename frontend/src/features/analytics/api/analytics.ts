// Analytics report payloads and the request that builds one from completed battles.

import type { AnalyticsController, AnalyticsReport, EloHistory } from '../../../shared/api/generated'
import { createApiClient } from '../../../shared/api/request'

export type { AnalyticsController, AnalyticsOutcome, AnalyticsReport, EloHistory } from '../../../shared/api/generated'
export { controllerName } from '../../../shared/domain/controllers'

export type ModelStats = AnalyticsReport['models'][number]
export type FactionStats = AnalyticsReport['factions'][number]
export type Matchup = AnalyticsReport['headToHead'][number]
export type UnitStats = AnalyticsReport['units'][number]
export type ModelUnit = AnalyticsReport['unitsByModel'][number]
export type UpgradeStats = AnalyticsReport['upgrades'][number]
export type MapStats = AnalyticsReport['maps'][number]
export type EloMatch = EloHistory['matches'][number]
export type EloChange = EloMatch['sides'][number]

// rulesVersion is omitted for the current rules, 'all' for every version, or one version.
export interface AnalyticsQuery {
  leagueId?: string
  rulesVersion?: string
  excludeFallback?: boolean
}

export class AnalyticsApiError extends Error {
  constructor(
    message: string,
    public readonly status?: number,
  ) {
    super(message)
    this.name = 'AnalyticsApiError'
  }
}

const analyticsFetch = createApiClient(AnalyticsApiError)

export async function getAnalytics(query: AnalyticsQuery, signal?: AbortSignal): Promise<AnalyticsReport> {
  const params = new URLSearchParams()
  if (query.leagueId) params.set('leagueId', query.leagueId)
  if (query.rulesVersion) params.set('rulesVersion', query.rulesVersion)
  if (query.excludeFallback) params.set('excludeFallback', 'true')
  const suffix = params.size ? `?${params}` : ''
  const response = await analyticsFetch(`/v1/analytics${suffix}`, { signal })
  if (response.ok) return (await response.json()) as AnalyticsReport
  if (response.status === 403) throw new AnalyticsApiError('This account cannot view statistics.', 403)
  throw new AnalyticsApiError('Statistics could not be loaded.', response.status)
}

export function controllerKey(controller: AnalyticsController) {
  return [
    controller.type,
    controller.profileId,
    controller.modelIdentifier,
    controller.reasoningEffort,
    controller.provider,
    controller.runtime,
  ].join('|')
}

// Older links use rules=all and fallback=exclude.
export function statisticsFilters(params: URLSearchParams) {
  return {
    leagueId: params.get('leagueId') ?? '',
    rulesVersion: params.get('rulesVersion') ?? (params.get('rules') === 'all' ? 'all' : ''),
    excludeFallback: params.get('fallback') !== 'include',
  }
}

export async function getElo(query: AnalyticsQuery, battleId: string, signal: AbortSignal): Promise<EloHistory> {
  const params = new URLSearchParams()
  if (query.leagueId) params.set('leagueId', query.leagueId)
  if (query.rulesVersion) params.set('rulesVersion', query.rulesVersion)
  if (query.excludeFallback === false) params.set('excludeFallback', 'false')
  if (battleId) params.set('battleId', battleId)
  const response = await analyticsFetch('/v1/analytics/elo' + (params.size ? `?${params}` : ''), { signal })
  if (!response.ok) throw new AnalyticsApiError('Elo history could not be loaded.', response.status)
  return response.json()
}
