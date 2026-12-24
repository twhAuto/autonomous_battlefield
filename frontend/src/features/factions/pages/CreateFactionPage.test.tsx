// Checks profile creation and editing, doctrine/background Unicode limits, save failures,
// duplicate-submission prevention, and the Player faction limit.

import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Link, MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { CreateFactionPage, doctrineTemplates } from './CreateFactionPage'
import { SessionContext } from '../../auth/SessionContext'
import { factionLimitMessage } from '../limits'
vi.mock('../components/BackgroundGenerator', () => ({ BackgroundGenerator: () => null }))
const id = '7f22e693-bacd-46bb-b942-64fa613cd388'
function show(path = '/factions/new') {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Link to="/factions/new">New faction</Link>
      <Routes>
        <Route path="/factions/new" element={<CreateFactionPage />} />
        <Route path="/factions/:id/edit" element={<CreateFactionPage />} />
      </Routes>
    </MemoryRouter>,
  )
}
describe('faction doctrine', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
    vi.spyOn(crypto, 'randomUUID').mockReturnValue(id)
  })
  it('starts a fresh form when navigating from editing to creation', async () => {
    vi.mocked(fetch).mockResolvedValue(
      new Response(JSON.stringify({ factions: [{ id, name: 'A', doctrine: 'Scout', background: 'Old roots' }] })),
    )
    const user = userEvent.setup()
    show(`/factions/${id}/edit`)
    expect(await screen.findByLabelText('Faction name')).toHaveValue('A')
    await user.click(screen.getByRole('link', { name: 'New faction' }))
    expect(screen.getByLabelText('Faction name')).toHaveValue('')
    expect(screen.getByLabelText('Doctrine')).toHaveValue(doctrineTemplates.Balanced)
    expect(screen.getByLabelText('Background (optional)')).toHaveValue('')
  })
  it('loads the next faction when navigating between edit routes', async () => {
    const other = '0b6f5d4e-3c2b-4a19-8e7d-6c5b4a3f2e1d'
    vi.mocked(fetch).mockImplementation(
      async () =>
        new Response(
          JSON.stringify({
            factions: [
              { id, name: 'A', doctrine: 'Scout', background: 'Old roots' },
              { id: other, name: 'B', doctrine: 'Hold', background: '' },
            ],
          }),
        ),
    )
    const user = userEvent.setup()
    render(
      <MemoryRouter initialEntries={[`/factions/${id}/edit`]}>
        <Link to={`/factions/${other}/edit`}>Edit B</Link>
        <Routes>
          <Route path="/factions/:id/edit" element={<CreateFactionPage />} />
        </Routes>
      </MemoryRouter>,
    )
    expect(await screen.findByLabelText('Faction name')).toHaveValue('A')
    await user.click(screen.getByRole('link', { name: 'Edit B' }))
    await waitFor(() => expect(screen.getByLabelText('Faction name')).toHaveValue('B'))
    expect(screen.getByLabelText('Doctrine')).toHaveValue('Hold')
    expect(screen.getByLabelText('Background (optional)')).toHaveValue('')
  })
  it('does not carry an edit load failure into creation', async () => {
    vi.mocked(fetch).mockResolvedValue(new Response(JSON.stringify({ factions: [] })))
    const user = userEvent.setup()
    show(`/factions/${id}/edit`)
    await screen.findByText('Faction not found.')
    await user.click(screen.getByRole('link', { name: 'New faction' }))
    expect(screen.getByLabelText('Faction name')).toHaveValue('')
    expect(screen.queryByText('Faction not found.')).not.toBeInTheDocument()
  })
  it('creates a generic profile without loading catalogs', async () => {
    vi.mocked(fetch).mockResolvedValue(new Response(null, { status: 201 }))
    const user = userEvent.setup()
    show()
    expect(fetch).not.toHaveBeenCalled()
    await user.type(screen.getByLabelText('Faction name'), '  Northwind  ')
    await user.type(screen.getByLabelText('Background (optional)'), ' Old roots ')

    await user.click(screen.getByRole('button', { name: 'Economic' }))
    await user.click(screen.getByRole('button', { name: 'CREATE FACTION' }))
    expect(fetch).toHaveBeenCalledWith(
      '/v1/factions',
      expect.objectContaining({
        body: JSON.stringify({
          id,
          name: 'Northwind',
          doctrine: doctrineTemplates.Economic,
          background: 'Old roots',
          emblem: 'star',
        }),
      }),
    )
    expect(await screen.findByText('Northwind has entered the battlefield.')).toBeInTheDocument()
  })
  it('requires nonblank doctrine and counts Unicode characters', () => {
    show()
    fireEvent.change(screen.getByLabelText('Faction name'), { target: { value: 'A' } })
    fireEvent.change(screen.getByLabelText('Doctrine'), { target: { value: ' ' } })
    expect(screen.getByRole('button', { name: 'CREATE FACTION' })).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Doctrine'), { target: { value: '😀'.repeat(4000) } })
    expect(screen.getByRole('button', { name: 'CREATE FACTION' })).toBeEnabled()
    fireEvent.change(screen.getByLabelText('Doctrine'), { target: { value: '😀'.repeat(4001) } })
    expect(screen.getByRole('alert')).toHaveTextContent('4,000')
    expect(screen.getByRole('button', { name: 'CREATE FACTION' })).toBeDisabled()
  })
  it('loads and edits an existing profile', async () => {
    vi.mocked(fetch)
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ factions: [{ id, name: 'A', doctrine: 'Scout', background: 'Old roots' }] })),
      )
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
    const user = userEvent.setup()
    show(`/factions/${id}/edit`)
    expect(screen.getByText('Loading faction…')).toBeInTheDocument()
    await user.clear(await screen.findByLabelText('Doctrine'))
    await user.type(screen.getByLabelText('Doctrine'), ' Defend ')
    expect(screen.getByLabelText('Background (optional)')).toHaveValue('Old roots')
    await user.clear(screen.getByLabelText('Background (optional)'))
    await user.type(screen.getByLabelText('Background (optional)'), ' New history ')
    await user.click(screen.getByRole('button', { name: 'SAVE FACTION' }))
    expect(fetch).toHaveBeenLastCalledWith(
      `/v1/factions/${id}`,
      expect.objectContaining({
        method: 'PUT',
        body: JSON.stringify({ name: 'A', doctrine: 'Defend', background: 'New history', emblem: 'star' }),
      }),
    )
    expect(await screen.findByText(/Changes apply to future battles/)).toBeInTheDocument()
  })
  it.each([404, 500])('reports an edit loading failure (%s)', async status => {
    vi.mocked(fetch).mockResolvedValue(
      new Response(status === 404 ? JSON.stringify({ factions: [] }) : null, { status: status === 404 ? 200 : status }),
    )
    show(`/factions/${id}/edit`)
    await waitFor(() => expect(screen.queryByText('Loading faction…')).not.toBeInTheDocument())
    expect(screen.queryByRole('button', { name: 'SAVE FACTION' })).not.toBeInTheDocument()
  })
  it('shows save failures and prevents duplicate submissions', async () => {
    let resolve!: (response: Response) => void
    vi.mocked(fetch).mockImplementation(
      () =>
        new Promise(r => {
          resolve = r
        }),
    )
    const user = userEvent.setup()
    show()
    await user.type(screen.getByLabelText('Faction name'), 'A')
    await user.click(screen.getByRole('button', { name: 'CREATE FACTION' }))
    expect(screen.getByRole('button', { name: 'SAVING…' })).toBeDisabled()
    resolve(new Response(null, { status: 409 }))
    expect(await screen.findByText(/identifier is already in use/)).toBeInTheDocument()
  })
})

it('validates optional Unicode backgrounds independently of doctrine', () => {
  show()
  fireEvent.change(screen.getByLabelText('Faction name'), { target: { value: 'A' } })
  const field = screen.getByLabelText('Background (optional)')
  fireEvent.change(field, { target: { value: '😀'.repeat(1000) } })
  expect(screen.getByRole('button', { name: 'CREATE FACTION' })).toBeEnabled()
  fireEvent.change(field, { target: { value: '😀'.repeat(1001) } })
  expect(screen.getByRole('alert')).toHaveTextContent('1,000')
  expect(screen.getByRole('button', { name: 'CREATE FACTION' })).toBeDisabled()
})

it('selects an emblem with the keyboard, previews it, saves it, and resets after creation', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(null, { status: 201 })))
  const user = userEvent.setup()
  const { container } = show()
  expect(screen.getAllByRole('radio')).toHaveLength(12)
  expect(screen.getByRole('radio', { name: 'Star' })).toBeChecked()
  screen.getByRole('radio', { name: 'Star' }).focus()
  await user.keyboard('{ArrowRight}')
  expect(screen.getByRole('radio', { name: 'Crown' })).toBeChecked()
  expect(container.querySelector('.preview-panel .emblem')).toHaveAttribute('data-emblem', 'crown')
  await user.type(screen.getByLabelText('Faction name'), 'Crownwatch')
  await user.click(screen.getByRole('button', { name: 'CREATE FACTION' }))
  expect(JSON.parse(vi.mocked(fetch).mock.calls[0][1]!.body as string).emblem).toBe('crown')
  await screen.findByText('Crownwatch has entered the battlefield.')
  expect(screen.getByRole('radio', { name: 'Star' })).toBeChecked()
})

it('restores a saved emblem and retains a new selection after a failed edit', async () => {
  vi.stubGlobal(
    'fetch',
    vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ factions: [{ id, name: 'A', doctrine: 'Scout', emblem: 'wolf' }] })),
      )
      .mockResolvedValueOnce(new Response(null, { status: 500 })),
  )
  const user = userEvent.setup()
  show(`/factions/${id}/edit`)
  expect(await screen.findByRole('radio', { name: 'Wolf' })).toBeChecked()
  await user.click(screen.getByRole('radio', { name: 'Moon' }))
  await user.click(screen.getByRole('button', { name: 'SAVE FACTION' }))
  await screen.findByText(/faction could not be updated/)
  expect(screen.getByRole('radio', { name: 'Moon' })).toBeChecked()
  expect(JSON.parse(vi.mocked(fetch).mock.calls[1][1]!.body as string).emblem).toBe('moon')
})

describe('Player faction limit', () => {
  const player = {
    enabled: true,
    authenticated: true,
    mode: 'cloudflare' as const,
    actor: { id: 'self', role: 'player' as const },
  }
  const showAsPlayer = () =>
    render(
      <SessionContext.Provider value={player}>
        <MemoryRouter initialEntries={['/factions/new']}>
          <Routes>
            <Route path="/factions/new" element={<CreateFactionPage />} />
          </Routes>
        </MemoryRouter>
      </SessionContext.Provider>,
    )
  const registry = (ownerId: string) =>
    new Response(JSON.stringify({ factions: [{ id, name: 'Northwind', doctrine: 'Hold', ownerId }] }))
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
    vi.spyOn(crypto, 'randomUUID').mockReturnValue(id)
  })

  it('shows the reason instead of the form to a Player who owns a faction', async () => {
    vi.mocked(fetch).mockResolvedValue(registry('self'))
    showAsPlayer()
    expect(screen.getByText('Checking your factions…')).toBeInTheDocument()
    expect(await screen.findByRole('note')).toHaveTextContent(factionLimitMessage)
    expect(screen.getByRole('link', { name: /view faction registry/i })).toHaveAttribute('href', '/factions')
    expect(screen.queryByLabelText('Faction name')).not.toBeInTheDocument()
  })

  it('lets a Player who owns none create one, then shows the reason', async () => {
    vi.mocked(fetch)
      .mockResolvedValueOnce(registry('someone-else'))
      .mockResolvedValueOnce(new Response(null, { status: 201 }))
    const user = userEvent.setup()
    showAsPlayer()
    await user.type(await screen.findByLabelText('Faction name'), 'Crownwatch')
    await user.click(screen.getByRole('button', { name: 'CREATE FACTION' }))
    expect(await screen.findByText('Crownwatch has entered the battlefield.')).toBeInTheDocument()
    expect(screen.getByRole('note')).toHaveTextContent(factionLimitMessage)
    expect(screen.queryByLabelText('Faction name')).not.toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: /view faction registry/i })).toHaveLength(1)
  })

  it('shows the form when the check fails and the reason when the API refuses', async () => {
    vi.mocked(fetch)
      .mockResolvedValueOnce(new Response(null, { status: 503 }))
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({ error: { code: 'conflict', message: 'players can own only one faction at a time' } }),
          { status: 409 },
        ),
      )
    const user = userEvent.setup()
    showAsPlayer()
    await user.type(await screen.findByLabelText('Faction name'), 'Crownwatch')
    await user.click(screen.getByRole('button', { name: 'CREATE FACTION' }))
    expect(await screen.findByRole('note')).toHaveTextContent(factionLimitMessage)
    expect(screen.queryByLabelText('Faction name')).not.toBeInTheDocument()
    expect(screen.queryByText(/identifier is already in use/)).not.toBeInTheDocument()
  })

  it('does not check the limit for an edit', async () => {
    vi.mocked(fetch).mockResolvedValue(registry('self'))
    render(
      <SessionContext.Provider value={player}>
        <MemoryRouter initialEntries={[`/factions/${id}/edit`]}>
          <Routes>
            <Route path="/factions/:id/edit" element={<CreateFactionPage />} />
          </Routes>
        </MemoryRouter>
      </SessionContext.Provider>,
    )
    expect(await screen.findByLabelText('Faction name')).toHaveValue('Northwind')
    expect(screen.queryByRole('note')).not.toBeInTheDocument()
    expect(fetch).toHaveBeenCalledTimes(1)
  })
})
