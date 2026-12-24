import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import type { EloHistory } from '../api/analytics'
import { eloChange, eloName, standings } from '../elo'
import { EloLeaderboard } from './EloLeaderboard'
import { BattleElo } from './EloMatch'

const history: EloHistory = {
  controllers: [
    { type: 'model', modelIdentifier: 'Alpha', reasoningEffort: 'low', runtime: 'cli', profileId: 'test' },
    { type: 'scripted' },
    { type: 'model', modelIdentifier: 'Beta' },
  ],
  matches: [
    {
      battleId: 'a',
      rulesVersion: '8',
      score: 0,
      fallback: false,
      sides: [
        { controller: 0, before: 1500, after: 1484 },
        { controller: 1, before: 1500, after: 1516 },
      ],
    },
    {
      battleId: 'b',
      rulesVersion: '9',
      score: 0.5,
      fallback: false,
      sides: [
        { controller: 0, before: 1484, after: 1485.47 },
        { controller: 1, before: 1516, after: 1514.53 },
      ],
    },
    {
      battleId: 'c',
      rulesVersion: '9',
      score: 1,
      fallback: true,
      sides: [
        { controller: 2, before: 1500, after: 1516.67 },
        { controller: 1, before: 1514.53, after: 1497.86 },
      ],
    },
  ],
  selfPlay: 3,
  excludedForFallback: 0,
}

function serve(result: Partial<EloHistory>, status = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => new Response(JSON.stringify(result), { status })),
  )
}
afterEach(() => vi.unstubAllGlobals())

it('shows the standings at the selected battle and compares two distinct controllers', async () => {
  serve(history)
  render(
    <MemoryRouter initialEntries={['/analytics?leagueId=cup&rulesVersion=all&fallback=include']}>
      <EloLeaderboard />
    </MemoryRouter>,
  )
  const table = await screen.findByRole('table', { name: 'Elo rankings' })
  const rows = () => within(table).getAllByRole('row')
  expect(within(rows()[1]).getByRole('rowheader')).toHaveTextContent('Beta')
  expect(
    within(rows()[1])
      .getAllByRole('cell')
      .map(cell => cell.textContent),
  ).toEqual(['#1', '1517*', '1517', '1', '1–0–0'])
  expect(within(rows()[2]).getByRole('rowheader')).toHaveTextContent('Deterministic · Scripted')
  expect(
    within(rows()[2])
      .getAllByRole('cell')
      .map(cell => cell.textContent),
  ).toEqual(['#2', '1498*', '1516', '3', '1–1–1'])
  expect(screen.getByText(/Fallback used/)).toBeVisible()
  expect(screen.getByRole('link')).toHaveAttribute('href', '/battles/c?leagueId=cup&rulesVersion=all&fallback=include')
  const chart = screen.getByRole('figure', { name: /Elo through 3 rated battles/ })
  expect(chart).toHaveAccessibleName(/Beta at 1517, Deterministic/)
  const first = screen.getByLabelText('First controller')
  await userEvent.selectOptions(first, '0')
  expect(first).toHaveFocus()
  expect(chart).toHaveAccessibleName(/Alpha · low · CLI at 1485/)
  expect(within(screen.getByLabelText('Second controller')).getByRole('option', { name: /Alpha/ })).toBeDisabled()
  const slider = screen.getByRole('slider')
  fireEvent.change(slider, { target: { value: '2' } })
  expect(screen.getAllByText(/^Draw ·/)).toHaveLength(2)
  expect(screen.getByText('1516 → 1514.53 (-1.47)')).toBeVisible()
  expect(screen.queryByText(/Fallback used/)).not.toBeInTheDocument()
  expect(rows()).toHaveLength(3)
  fireEvent.change(slider, { target: { value: '1' } })
  expect(within(rows()[1]).getByRole('rowheader')).toHaveTextContent('Deterministic · Scripted')
  expect(within(rows()[1]).getAllByRole('cell')[1]).toHaveTextContent('1516*')
  expect(screen.getByRole('link')).toHaveAttribute('href', expect.stringContaining('/battles/a?'))
  expect(screen.getByText('1500 → 1484 (-16)')).toBeVisible()
})

it('retains the unrounded high point and only counts games up to the cursor', () => {
  expect(standings(history, 2)[0]).toMatchObject({
    rating: 1514.53,
    peak: 1516,
    games: 2,
    wins: 1,
    draws: 1,
    losses: 0,
  })
  expect(standings(history, 3)[0].peak).toBe(1516.67)
})

it('handles empty and failed history without inventing a leader', async () => {
  serve({ matches: [], controllers: [], selfPlay: 3, excludedForFallback: 2 })
  const view = render(
    <MemoryRouter>
      <EloLeaderboard />
    </MemoryRouter>,
  )
  expect(await screen.findByText(/No rated battles match/)).toBeVisible()
  expect(screen.getByText(/2 excluded for fallbacks/)).toBeVisible()
  expect(screen.queryByRole('slider')).toBeNull()
  view.unmount()
  serve({}, 500)
  render(
    <MemoryRouter>
      <EloLeaderboard />
    </MemoryRouter>,
  )
  expect(await screen.findByText(/Elo history unavailable/)).toBeVisible()
})

it('uses a single-battle lookup in the selected pool', async () => {
  serve({ ...history, matches: [history.matches[2]] })
  render(
    <MemoryRouter initialEntries={['/battles/c?leagueId=cup&fallback=include&rulesVersion=all']}>
      <BattleElo id="c" />
    </MemoryRouter>,
  )
  expect(await screen.findByRole('region', { name: 'Elo changes' })).toHaveTextContent('LEAGUE ELO · ALL RULES')
  expect(screen.getByText('1514.53 → 1497.86 (-16.67)')).toBeVisible()
  expect(fetch).toHaveBeenCalledWith(
    expect.stringContaining('/analytics/elo?leagueId=cup&rulesVersion=all&excludeFallback=false&battleId=c'),
    expect.anything(),
  )
})

it.each([
  [1, 0, /same controller/],
  [0, 1, /used a fallback/],
] as const)('explains an unrated battle for exclusions %i, %i', async (selfPlay, excludedForFallback, reason) => {
  serve({ matches: [], selfPlay, excludedForFallback })
  render(
    <MemoryRouter>
      <BattleElo id="a" />
    </MemoryRouter>,
  )
  expect(await screen.findByText(reason)).toBeVisible()
  expect(fetch).toHaveBeenCalledWith(expect.stringMatching(/elo\?battleId=a$/), expect.anything())
})
it('shows fractional rewards to favorites, equal draws and distinct profiles', () => {
  expect(eloChange(2300, 2300 + 32 / 101)).toBe('2300 → 2300.32 (+0.32)')
  expect(eloChange(1500, 1500)).toBe('1500 → 1500 (0)')
  expect(eloChange(900, 899.999)).toContain('loss <0.01')
  expect(eloChange(2300, 2300.001)).toContain('gain <0.01')
  const sameModel = {
    ...history,
    controllers: [history.controllers[0], { ...history.controllers[0], profileId: 'alt' }],
  }
  expect(eloName(sameModel, 1)).toBe('Alpha · low · CLI · alt')
})

it('shares first place for tied ratings and removes provisional markers at ten games', async () => {
  const draw = {
    ...history.matches[0],
    score: 0.5,
    sides: [
      { controller: 0, before: 1500, after: 1500 },
      { controller: 1, before: 1500, after: 1500 },
    ],
  } satisfies EloHistory['matches'][number]
  serve({ ...history, matches: Array.from({ length: 10 }, (_, i) => ({ ...draw, battleId: String(i) })) })
  render(
    <MemoryRouter>
      <EloLeaderboard />
    </MemoryRouter>,
  )
  const table = await screen.findByRole('table', { name: 'Elo rankings' })
  expect(within(table).getAllByText('#1')).toHaveLength(2)
  expect(table).not.toHaveTextContent('*')
  expect(within(table).getAllByText('0–10–0')).toHaveLength(2)
})
