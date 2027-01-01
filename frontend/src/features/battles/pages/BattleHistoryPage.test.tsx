// Checks battle-history status and rules-version filters, cursor navigation, browser
// history, stale-request handling, and return links from battle details.

import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { beforeEach, expect, it, vi } from 'vitest'
import { BattleHistoryPage } from './BattleHistoryPage'
import { listBattles, listRulesVersions, type BattleSummary } from '../api/battles'
import { BattleHeader } from '../components/BattlePresentation'
import type { BattleRun } from '../api/battles'

vi.mock('../api/battles', async original => ({
  ...(await original<typeof import('../api/battles')>()),
  listBattles: vi.fn(),
  listRulesVersions: vi.fn(),
}))
const summary: BattleSummary = {
  id: '00000000-0000-0000-0000-000000000001',
  scenarioId: 'siege',
  rulesVersion: '13',
  participants: [
    { id: 'north', name: 'North', controller: { type: 'scripted' } },
    { id: 'south', name: 'South', controller: { type: 'scripted' } },
  ],
  status: 'completed',
  paused: false,
  requestedTicks: 25,
  currentTick: 20,
  createdAt: '2026-09-07T00:00:00Z',
  startedAt: null,
  completedAt: null,
  outcome: { winnerFactionId: 'north', reason: 'castle_destroyed' },
}
function LocationProbe() {
  const location = useLocation()
  const navigate = useNavigate()
  return (
    <>
      <output data-testid="location">{location.pathname + location.search}</output>
      <button type="button" onClick={() => navigate(-1)}>
        Browser back
      </button>
    </>
  )
}
function renderHistory(path = '/battles') {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <LocationProbe />
      <Routes>
        <Route path="/battles" element={<BattleHistoryPage />} />
        <Route
          path="/battles/:id"
          element={
            <BattleHeader
              battle={{ ...summary, attempt: 1 } as unknown as BattleRun}
              battleTitle="North vs South"
              connection="settled"
              connectionMessage=""
              retryConnection={() => {}}
            />
          }
        />
      </Routes>
    </MemoryRouter>,
  )
}
beforeEach(() => {
  vi.mocked(listBattles).mockReset()
  vi.mocked(listRulesVersions)
    .mockReset()
    .mockResolvedValue({ current: '13', versions: ['13', '12'] })
})

it('names who started each battle when the name is known', async () => {
  vi.mocked(listBattles).mockResolvedValue({
    battles: [
      { ...summary, ownerName: 'Admin' },
      { ...summary, id: 'named', ownerName: 'Iron Duke' },
      { ...summary, id: 'unknown' },
    ],
    nextCursor: null,
  })
  renderHistory()
  expect(await screen.findByText('Started by Admin')).toBeInTheDocument()
  expect(screen.getByText('Started by Iron Duke')).toBeInTheDocument()
  expect(screen.getAllByText(/^Started by/)).toHaveLength(2)
})

it('renders summaries and distinguishes a draw from absent outcomes', async () => {
  vi.mocked(listBattles).mockResolvedValue({
    battles: [
      summary,
      { ...summary, id: 'draw', outcome: { winnerFactionId: null, reason: 'tick_limit' } },
      { ...summary, id: 'unknown-winner', outcome: { winnerFactionId: 'old-id', reason: 'castle_destroyed' } },
      { ...summary, id: 'missing', outcome: null },
      { ...summary, id: 'failed', status: 'failed', outcome: null },
      { ...summary, id: 'stopped', status: 'stopped', outcome: null },
      { ...summary, id: 'paused', status: 'running', paused: true, outcome: null },
    ],
    nextCursor: null,
  })
  renderHistory()
  expect(await screen.findByText('North wins')).toBeInTheDocument()
  expect(screen.getAllByText('Draw')).toHaveLength(1)
  expect(screen.getByText('old-id wins')).toBeInTheDocument()
  expect(screen.getAllByText('—')).toHaveLength(4)
  expect(screen.queryByText(summary.id)).not.toBeInTheDocument()
  expect(screen.getAllByText('20 / 25 ticks')).toHaveLength(7)
  expect(screen.getByRole('button', { name: /previous/i })).toBeDisabled()
  expect(screen.getByRole('button', { name: /next/i })).toBeDisabled()
})

it('paginates and restores earlier cursors', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockImplementation(async ({ cursor }) => ({
    battles: [{ ...summary, id: cursor || 'first' }],
    nextCursor: cursor === 'third' ? null : cursor === 'second' ? 'third' : 'second',
  }))
  renderHistory('/battles?status=completed')
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/first'),
  )
  await user.click(screen.getByRole('button', { name: /next/i }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/second'),
  )
  expect(screen.getByTestId('location')).toHaveTextContent('status=completed&previous=&cursor=second')
  await user.click(screen.getByRole('button', { name: /next/i }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/third'),
  )
  await user.click(screen.getByRole('button', { name: /previous/i }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/second'),
  )
  await user.click(screen.getByRole('button', { name: /previous/i }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/first'),
  )
  expect(screen.getByTestId('location').textContent).toBe('/battles?status=completed')
})

it('restores the previous page through browser back', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockImplementation(async ({ cursor }) => ({
    battles: [{ ...summary, id: cursor || 'first' }],
    nextCursor: cursor ? null : 'second',
  }))
  renderHistory('/battles?status=completed')
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/first'),
  )
  await user.click(screen.getByRole('button', { name: /next/i }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/second'),
  )
  await user.click(screen.getByRole('button', { name: 'Browser back' }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/first'),
  )
  expect(screen.getByTestId('location').textContent).toBe('/battles?status=completed')
})

it('refreshes an older page back to the newest results', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockImplementation(async ({ cursor }) => ({
    battles: [{ ...summary, id: cursor || 'first' }],
    nextCursor: cursor ? null : 'second',
  }))
  renderHistory('/battles?status=completed')
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/first'),
  )
  await user.click(screen.getByRole('button', { name: /next/i }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/second'),
  )
  await user.click(screen.getByRole('button', { name: /refresh/i }))
  await waitFor(() =>
    expect(screen.getByRole('link', { name: 'Open battle →' })).toHaveAttribute('href', '/battles/first'),
  )
  expect(screen.getByTestId('location').textContent).toBe('/battles?status=completed')
})

it('resets pagination when filtering and distinguishes filtered empty results', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockResolvedValue({ battles: [], nextCursor: null })
  renderHistory('/battles?cursor=old')
  await screen.findByText('No matching battles')
  await user.selectOptions(screen.getByRole('combobox', { name: 'Status' }), 'paused')
  await waitFor(() =>
    expect(listBattles).toHaveBeenLastCalledWith(
      { status: 'paused', rulesVersion: '', cursor: '' },
      expect.any(AbortSignal),
    ),
  )
  expect(screen.getByTestId('location').textContent).toBe('/battles?status=paused')
  await user.selectOptions(screen.getByRole('combobox', { name: 'Status' }), '')
  await screen.findByText('No battles yet')
  expect(screen.getByTestId('location').textContent).toBe('/battles')
})

it('supports loading, errors, retry, and refresh on the first page', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles)
    .mockRejectedValueOnce(new Error('Unavailable'))
    .mockResolvedValue({ battles: [], nextCursor: null })
  renderHistory()
  expect(await screen.findByRole('alert')).toHaveTextContent('Unavailable')
  await user.click(screen.getByRole('button', { name: 'RETRY' }))
  await screen.findByText('No battles yet')
  expect(screen.getByRole('link', { name: 'STAGE BATTLE →' })).toHaveAttribute('href', '/battles/new')
  await user.click(screen.getByRole('button', { name: 'REFRESH' }))
  await waitFor(() => expect(listBattles).toHaveBeenCalledTimes(3))
})

it('does not display stale successful or failed requests after changing filters', async () => {
  const user = userEvent.setup()
  let resolveFirst!: (value: Awaited<ReturnType<typeof listBattles>>) => void
  let rejectSecond!: (error: unknown) => void
  vi.mocked(listBattles)
    .mockImplementationOnce(
      () =>
        new Promise(resolve => {
          resolveFirst = resolve
        }),
    )
    .mockImplementationOnce(
      () =>
        new Promise((_resolve, reject) => {
          rejectSecond = reject
        }),
    )
    .mockResolvedValue({ battles: [], nextCursor: null })
  renderHistory()
  expect(screen.getByText('Loading battle history…')).toHaveRole('status')
  const firstSignal = vi.mocked(listBattles).mock.calls[0][1]
  await user.selectOptions(screen.getByRole('combobox', { name: 'Status' }), 'running')
  expect(firstSignal?.aborted).toBe(true)
  await user.selectOptions(screen.getByRole('combobox', { name: 'Status' }), 'failed')
  await screen.findByText('No matching battles')
  await act(async () => {
    resolveFirst({ battles: [summary], nextCursor: null })
    rejectSecond(new Error('Obsolete'))
  })
  expect(screen.queryByText('North wins')).not.toBeInTheDocument()
  expect(screen.queryByText('Obsolete')).not.toBeInTheDocument()
})

it('cancels on unmount, handles non-Error failures, and allows correcting unknown URL filters', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockRejectedValueOnce('failure').mockResolvedValue({ battles: [], nextCursor: null })
  const view = renderHistory('/battles?status=unknown')
  expect(await screen.findByRole('alert')).toHaveTextContent('Battle history could not be loaded.')
  expect(screen.getByRole('option', { name: 'Unknown status' })).toBeInTheDocument()
  await user.selectOptions(screen.getByRole('combobox', { name: 'Status' }), '')
  await screen.findByText('No battles yet')
  const signal = vi.mocked(listBattles).mock.calls.at(-1)?.[1]
  view.unmount()
  expect(signal?.aborted).toBe(true)
})

it('opens details, and browser back returns to the filtered page', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockResolvedValue({ battles: [summary], nextCursor: null })
  renderHistory('/battles?status=completed&cursor=page2&previous=')
  await user.click(await screen.findByRole('link', { name: 'Open battle →' }))
  expect(screen.getByRole('heading', { name: 'North vs South' })).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Browser back' }))
  await screen.findByRole('table')
  expect(listBattles).toHaveBeenLastCalledWith(
    { status: 'completed', rulesVersion: '', cursor: 'page2' },
    expect.any(AbortSignal),
  )
})

it('restores the first page from a directly loaded cursor without prior cursors', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockResolvedValue({ battles: [], nextCursor: null })
  renderHistory('/battles?cursor=older')
  await screen.findByText('No matching battles')
  await user.click(screen.getByRole('button', { name: /previous/i }))
  expect(await screen.findByText('No battles yet')).toBeInTheDocument()
})

it('shows the rules version of each battle and filters by one alongside the status', async () => {
  const user = userEvent.setup()
  vi.mocked(listBattles).mockResolvedValue({ battles: [summary], nextCursor: null })
  renderHistory('/battles?status=completed&cursor=old')
  expect(await screen.findByText('v13')).toBeInTheDocument()
  const rules = screen.getByRole('combobox', { name: 'Rules' })
  expect(await screen.findByRole('option', { name: 'v13 (current)' })).toBeInTheDocument()
  await user.selectOptions(rules, '12')
  await waitFor(() =>
    expect(listBattles).toHaveBeenLastCalledWith(
      { status: 'completed', rulesVersion: '12', cursor: '' },
      expect.any(AbortSignal),
    ),
  )
  expect(screen.getByTestId('location').textContent).toBe('/battles?status=completed&rulesVersion=12')
  await user.selectOptions(screen.getByRole('combobox', { name: 'Status' }), '')
  expect(screen.getByTestId('location').textContent).toBe('/battles?rulesVersion=12')
  await user.selectOptions(rules, '')
  expect(screen.getByTestId('location').textContent).toBe('/battles')
})

it('keeps a linked rules version selectable when the version list is unavailable', async () => {
  vi.mocked(listRulesVersions).mockRejectedValue(new Error('offline'))
  vi.mocked(listBattles).mockResolvedValue({ battles: [], nextCursor: null })
  renderHistory('/battles?rulesVersion=7')
  expect(await screen.findByText('Change the filters or refresh to see the latest battles.')).toBeInTheDocument()
  expect(screen.getByRole('combobox', { name: 'Rules' })).toHaveValue('7')
  expect(screen.getByRole('option', { name: 'v7' })).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'STAGE BATTLE →' })).not.toBeInTheDocument()
})

it('marks a battle without a recorded rules version', async () => {
  vi.mocked(listBattles).mockResolvedValue({ battles: [{ ...summary, rulesVersion: '' }], nextCursor: null })
  renderHistory()
  expect(await screen.findByText('North wins')).toBeInTheDocument()
  expect(screen.getAllByRole('cell').find(cell => cell.dataset.label === 'Rules')).toHaveTextContent('—')
})
