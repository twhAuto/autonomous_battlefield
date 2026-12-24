import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it, vi } from 'vitest'
import type { BattleMap, BattleState } from '../api/battles'
import type { WorldFrame } from '../world/frame'
import { canAnimate } from '../world/frame'
import { Battlefield, useBattleView } from './Battlefield'

const scene = vi.hoisted(() => ({
  show: vi.fn<(frame: WorldFrame) => void>(),
  dispose: vi.fn(),
  setLighting: vi.fn(),
  setDetail: vi.fn(),
  refreshMarkers: vi.fn(),
  ground: vi.fn(),
}))
const createWorld = vi.hoisted(() => vi.fn(() => scene))
vi.mock('../world/scene', () => ({ createWorld }))

const map: BattleMap = {
  width: 3,
  height: 2,
  rows: ['...', '..f'],
  kind: 'authored',
  castleSpawns: [
    { x: 0, y: 0 },
    { x: 2, y: 1 },
  ],
  economySites: [[], []],
}

function Snapshot({
  tick,
  attempt = 1,
  paused = false,
  row = '...',
  blue = 'a',
  name = 'Blue',
}: Readonly<{
  tick: number
  attempt?: number
  paused?: boolean
  row?: string
  blue?: string
  name?: string
}>) {
  const view = useBattleView()
  const state: BattleState = { battleId: 'b', tick, units: [], buildings: [], factions: [] }
  return (
    <Battlefield
      view={view}
      liveStatus={paused ? 'paused' : 'live'}
      map={{
        ...map,
        rows: [row, '..f'],
        castleSpawns: [
          { x: 0, y: 0 },
          { x: 2, y: 1 },
        ],
      }}
      names={
        new Map([
          [blue, name],
          ['b', 'Red'],
        ])
      }
      state={state}
      duration={paused ? 0 : 1000}
      revision={attempt}
      final={false}
    />
  )
}

beforeEach(() => vi.clearAllMocks())

it('reuses a live scene on status polls, animates adjacent frames and resets after gaps, pause or attempt changes', async () => {
  const { rerender, unmount } = render(<Snapshot tick={5} />)
  expect(createWorld).not.toHaveBeenCalled()
  const user = userEvent.setup()
  await user.click(screen.getByRole('button', { name: '3D battlefield' }))
  const camera = await screen.findByLabelText('Battlefield camera')
  await user.click(screen.getByRole('button', { name: 'Ground view' }))
  expect(scene.ground).toHaveBeenCalledOnce()
  await user.selectOptions(screen.getByLabelText('Lighting'), 'dawn')
  await user.selectOptions(screen.getByLabelText('Unit detail'), 'low')
  const first = scene.show.mock.lastCall![0]
  scene.show.mockClear()
  rerender(<Snapshot tick={6} name="Renamed" />)
  rerender(<Snapshot tick={6} name="Renamed" />)
  rerender(<Snapshot tick={10} />)
  rerender(<Snapshot tick={11} paused />)
  rerender(<Snapshot tick={12} attempt={2} />)
  const frames = [first, ...scene.show.mock.calls.map(([frame]) => frame)]
  expect(frames.map(frame => frame.state.tick)).toEqual([5, 6, 6, 10, 11, 12])
  expect(frames.map((f, i) => canAnimate(frames[i - 1], f))).toEqual([false, true, false, false, false, false])
  expect(screen.getByLabelText('Battlefield camera')).toBe(camera)
  expect(screen.getByLabelText('Lighting')).toHaveValue('dawn')
  expect(screen.getByLabelText('Unit detail')).toHaveValue('low')
  expect(createWorld).toHaveBeenCalledOnce()
  expect(scene.dispose).not.toHaveBeenCalled()
  unmount()
  expect(scene.dispose).toHaveBeenCalledOnce()
})

it('rebuilds only for changed geography or faction identities and cleans up on a switch back to 2D', async () => {
  const { rerender } = render(<Snapshot tick={1} />)
  fireEvent.click(screen.getByRole('button', { name: '3D battlefield' }))
  await screen.findByLabelText('Battlefield camera')
  rerender(<Snapshot tick={2} row=".f." />)
  await waitFor(() => expect(createWorld).toHaveBeenCalledTimes(2))
  rerender(<Snapshot tick={3} row=".f." blue="new" />)
  await waitFor(() => expect(createWorld).toHaveBeenCalledTimes(3))
  fireEvent.click(screen.getByRole('button', { name: '2D tactical map' }))
  expect(scene.dispose).toHaveBeenCalledTimes(3)
  expect(screen.getByText('HEX TACTICAL MAP · TICK 3')).toBeInTheDocument()
})
