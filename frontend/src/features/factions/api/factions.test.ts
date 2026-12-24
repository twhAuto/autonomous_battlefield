// Checks faction/ruleset reads and profile writes, request encoding, cancellation, and
// server/network error messages.

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createFaction, deleteFaction, FactionApiError, listFactionRulesets, listFactions } from './factions'
import { factionLimitMessage } from '../limits'

const faction = {
  id: '7f22e693-bacd-46bb-b942-64fa613cd388',
  name: 'Northwind',
  doctrine: 'Defend your castle.',
}

describe('faction API', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
  })

  it('lists factions', async () => {
    vi.mocked(fetch).mockResolvedValue(jsonResponse({ factions: [faction], nextCursor: null }))

    await expect(listFactions()).resolves.toEqual([faction])
    expect(fetch).toHaveBeenCalledExactlyOnceWith('/v1/factions?limit=100', {
      signal: undefined,
      headers: { 'X-Requested-With': 'XMLHttpRequest' },
    })
  })

  it('follows every page in order and fails as a whole', async () => {
    const second = { ...faction, id: '4db8d152-1e04-4d10-8824-859c6ed72878', name: 'Verdant Accord' }
    vi.mocked(fetch)
      .mockResolvedValueOnce(jsonResponse({ factions: [faction], nextCursor: 'a-b_c' }))
      .mockResolvedValueOnce(jsonResponse({ factions: [second], nextCursor: null }))
    const { signal } = new AbortController()
    await expect(listFactions(signal)).resolves.toEqual([faction, second])
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(fetch).toHaveBeenLastCalledWith('/v1/factions?limit=100&cursor=a-b_c', expect.objectContaining({ signal }))

    vi.mocked(fetch)
      .mockResolvedValueOnce(jsonResponse({ factions: [faction], nextCursor: 'a-b_c' }))
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
    await expect(listFactions()).rejects.toMatchObject({ status: 503 })
  })

  it('discovers faction rulesets', async () => {
    const ruleset = { id: 'castle-siege-v1', version: '1', designBudget: 120, units: [], upgrades: [] }
    vi.mocked(fetch).mockResolvedValue(jsonResponse({ rulesets: [ruleset] }))
    await expect(listFactionRulesets()).resolves.toEqual([ruleset])
    expect(fetch).toHaveBeenCalledWith('/v1/faction-rulesets', {
      signal: undefined,
      headers: { 'X-Requested-With': 'XMLHttpRequest' },
    })
  })

  it('maps list HTTP and network failures', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(new Response(null, { status: 503 }))
    await expect(listFactions()).rejects.toMatchObject({
      name: 'FactionApiError',
      status: 503,
      message: expect.stringContaining('registry could not be loaded'),
    })

    vi.mocked(fetch).mockRejectedValueOnce(new TypeError('offline'))
    await expect(listFactions()).rejects.toThrow('The command post is unreachable')

    const abort = new DOMException('aborted', 'AbortError')
    vi.mocked(fetch).mockRejectedValueOnce(abort)
    await expect(listFactions()).rejects.toBe(abort)
  })

  it('maps ruleset failures and preserves cancellation', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(new Response(null, { status: 503 }))
    await expect(listFactionRulesets()).rejects.toMatchObject({
      name: 'FactionApiError',
      status: 503,
      message: 'Faction design rules could not be loaded.',
    })

    vi.mocked(fetch).mockRejectedValueOnce(new TypeError('offline'))
    await expect(listFactionRulesets()).rejects.toEqual(
      new FactionApiError('The command post is unreachable. Check that the battlefield server is running.'),
    )

    const controller = new AbortController()
    const abort = new DOMException('aborted', 'AbortError')
    vi.mocked(fetch).mockRejectedValueOnce(abort)
    await expect(listFactionRulesets(controller.signal)).rejects.toBe(abort)
    expect(fetch).toHaveBeenLastCalledWith('/v1/faction-rulesets', {
      signal: controller.signal,
      headers: { 'X-Requested-With': 'XMLHttpRequest' },
    })
  })

  it('creates a faction', async () => {
    vi.mocked(fetch).mockResolvedValue(new Response(null, { status: 201 }))

    await expect(createFaction(faction)).resolves.toBeUndefined()
    expect(fetch).toHaveBeenCalledWith('/v1/factions', {
      method: 'POST',
      headers: { 'content-type': 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
      body: JSON.stringify(faction),
    })
  })

  it.each([
    [409, 'identifier is already in use'],
    [400, 'server rejected these faction details'],
    [422, 'faction details are invalid'],
    [500, 'faction could not be created'],
  ])('maps create status %d', async (status, message) => {
    vi.mocked(fetch).mockResolvedValue(new Response(null, { status }))
    await expect(createFaction(faction)).rejects.toMatchObject({
      name: 'FactionApiError',
      status,
      message: expect.stringContaining(message),
    })
  })

  it('tells the faction limit apart from a reused identifier', async () => {
    const refusal = (code: string) =>
      new Response(JSON.stringify({ error: { code, message: 'refused' } }), { status: 409 })
    vi.mocked(fetch).mockResolvedValueOnce(refusal('conflict'))
    await expect(createFaction(faction)).rejects.toMatchObject({
      status: 409,
      code: 'conflict',
      message: factionLimitMessage,
    })
    vi.mocked(fetch).mockResolvedValueOnce(refusal('already_exists'))
    await expect(createFaction(faction)).rejects.toMatchObject({
      status: 409,
      code: 'already_exists',
      message: expect.stringContaining('identifier is already in use'),
    })
  })

  it('returns the blueprint validation detail supplied by the server', async () => {
    vi.mocked(fetch).mockResolvedValue(new Response('invalid faction blueprint: unknown ruleset ""\n', { status: 422 }))

    await expect(createFaction(faction)).rejects.toMatchObject({
      status: 422,
      message: 'invalid faction blueprint: unknown ruleset ""',
    })
  })

  it('shows the envelope message rather than raw JSON for a 422', async () => {
    vi.mocked(fetch).mockResolvedValue(
      new Response(
        JSON.stringify({
          error: {
            code: 'validation_failed',
            message: 'invalid faction blueprint: unknown ruleset ""',
            requestId: 'req-9',
          },
        }),
        { status: 422, headers: { 'Content-Type': 'application/json' } },
      ),
    )

    await expect(createFaction(faction)).rejects.toMatchObject({
      status: 422,
      message: 'invalid faction blueprint: unknown ruleset ""',
    })
  })

  it('maps create network failures', async () => {
    vi.mocked(fetch).mockRejectedValue(new TypeError('offline'))
    await expect(createFaction(faction)).rejects.toEqual(
      new FactionApiError('The command post is unreachable. Check that the battlefield server is running.'),
    )
  })

  it('deletes a faction', async () => {
    vi.mocked(fetch).mockResolvedValue(new Response(null, { status: 204 }))
    await expect(deleteFaction(faction.id)).resolves.toBeUndefined()
    expect(fetch).toHaveBeenCalledWith(`/v1/factions/${faction.id}`, {
      method: 'DELETE',
      headers: { 'X-Requested-With': 'XMLHttpRequest' },
    })
  })

  it.each([
    [404, 'no longer exists'],
    [400, 'identifier is invalid'],
    [500, 'could not be deleted'],
  ])('maps delete status %d', async (status, message) => {
    vi.mocked(fetch).mockResolvedValue(new Response(null, { status }))
    await expect(deleteFaction(faction.id)).rejects.toMatchObject({ status, message: expect.stringContaining(message) })
  })

  it('maps delete network failures', async () => {
    vi.mocked(fetch).mockRejectedValue(new TypeError('offline'))
    await expect(deleteFaction(faction.id)).rejects.toThrow('command post is unreachable')
  })
})

function jsonResponse(value: unknown) {
  return new Response(JSON.stringify(value), {
    status: 200,
    headers: { 'content-type': 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
  })
}
