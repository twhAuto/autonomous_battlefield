// League API payloads and requests: create, list, read and cancel AI leagues, and
// disqualify their entrants.

import type {
  CreateLeagueRequest,
  DisqualifyLeagueEntrantRequest,
  League,
  LeagueFixture,
  ListLeaguesResponse,
} from '../../../shared/api/generated'
import { createApiClient, errorMessage } from '../../../shared/api/request'

export type {
  CreateLeagueRequest as CreateLeagueInput,
  League,
  LeagueFixture,
  LeagueProgress,
  LeagueStage,
  LeagueStanding,
  LeagueSummary,
  ListLeaguesResponse,
} from '../../../shared/api/generated'
export type LeagueStatus = League['status']
export type LeagueEntrant = League['entrants'][number]
export type LeagueDisqualification = NonNullable<LeagueEntrant['disqualification']>
export type LeagueTie = League['knockout'][number]
export type LeagueScheduling = ListLeaguesResponse['scheduling']
export type FixtureStatus = LeagueFixture['status']
export type GroupLetter = LeagueEntrant['group']

export class LeagueApiError extends Error {
  constructor(
    message: string,
    public readonly status?: number,
  ) {
    super(message)
    this.name = 'LeagueApiError'
  }
}

const leagueFetch = createApiClient(LeagueApiError)

/** Lists leagues, newest first; a rules version keeps only leagues with a battle on it. */
export async function listLeagues(
  signal?: AbortSignal,
  query: { rulesVersion?: string } = {},
): Promise<ListLeaguesResponse> {
  const params = query.rulesVersion ? `?${new URLSearchParams({ rulesVersion: query.rulesVersion })}` : ''
  const response = await leagueFetch(`/v1/leagues${params}`, { signal })
  if (!response.ok) throw new LeagueApiError('Leagues could not be loaded.', response.status)
  return (await response.json()) as ListLeaguesResponse
}

export async function getLeague(id: string, signal?: AbortSignal): Promise<League> {
  const response = await leagueFetch(`/v1/leagues/${encodeURIComponent(id)}`, { signal })
  if (response.ok) return (await response.json()) as League
  if (response.status === 404) throw new LeagueApiError('This league could not be found.', 404)
  throw new LeagueApiError('The league could not be loaded.', response.status)
}

const createErrors: Record<number, string> = {
  400: 'The league was rejected. Check the name, maps, timing and that every group has four different factions.',
  403: 'Only administrators can start a league.',
  404: 'A selected faction or map no longer exists. Reload and try again.',
  409: 'That league identifier is already in use. Reload the form and try again.',
  422: 'An entrant cannot play on a selected map, or its model is unavailable.',
}

export async function createLeague(input: CreateLeagueRequest): Promise<League> {
  const response = await leagueFetch('/v1/leagues', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (response.ok) return (await response.json()) as League
  throw new LeagueApiError(
    createErrors[response.status] ?? 'The league could not be started. Please try again.',
    response.status,
  )
}

export async function cancelLeague(id: string): Promise<League> {
  const response = await leagueFetch(`/v1/leagues/${encodeURIComponent(id)}/cancel`, { method: 'POST' })
  if (response.ok) return (await response.json()) as League
  if (response.status === 409) throw new LeagueApiError('This league has already finished.', 409)
  throw new LeagueApiError('The league could not be cancelled.', response.status)
}

const disqualifyErrors: Record<number, string> = {
  400: 'The reason is too long. Keep it to 200 characters.',
  403: 'Only administrators can disqualify entrants.',
  404: 'This entrant or league no longer exists. Reload and try again.',
}

/** Removes an entrant from a running league; a 409 carries the server's reason it cannot. */
export async function disqualifyEntrant(id: string, entrant: number, reason: string): Promise<League> {
  const response = await leagueFetch(`/v1/leagues/${encodeURIComponent(id)}/entrants/${entrant}/disqualify`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ reason } satisfies DisqualifyLeagueEntrantRequest),
  })
  if (response.ok) return (await response.json()) as League
  const detail = response.status === 409 ? await errorMessage(response) : ''
  throw new LeagueApiError(
    disqualifyErrors[response.status] ??
      (detail ? `The entrant cannot be disqualified: ${detail}.` : 'The entrant could not be disqualified.'),
    response.status,
  )
}
