import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { getSpectatorFrames, type BattleRun, type BattleState } from '../api/battles'
import { useSmoothSpectator, viewingInterval } from './useSmoothSpectator'

vi.mock('../api/battles', () => ({ getSpectatorFrames: vi.fn() }))

const request = vi.mocked(getSpectatorFrames)
const preference = { smooth: true, interval: 1000 }
function state(tick: number): BattleState {
  return { battleId: 'fight', tick, factions: [], units: [], buildings: [] }
}
function battle(tick: number, changes: Partial<BattleRun> = {}): BattleRun {
  return {
    id: 'fight',
    status: 'running',
    paused: false,
    currentTick: tick,
    attempt: 1,
    state: state(tick),
    ...changes,
  } as BattleRun
}
function batch(from: number, length: number, attempt = 1) {
  return { battleId: 'fight', attempt, states: Array.from({ length }, (_, i) => state(from + i)) }
}
async function advance(ms = 1000) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}
function watch(smooth = true) {
  return renderHook((live: BattleRun) => useSmoothSpectator(live, { ...preference, smooth }), {
    initialProps: battle(0),
  })
}

beforeEach(() => {
  vi.useFakeTimers()
  request.mockReset().mockImplementation(async (_, attempt, from) => batch(from, 8, attempt))
})
afterEach(() => vi.useRealTimers())

it('uses the exact selected display interval with a fallback for unpaced maps', () => {
  expect(viewingInterval('250ms')).toBe(250)
  expect(viewingInterval('500ms')).toBe(500)
  expect(viewingInterval('1s')).toBe(1000)
  expect(viewingInterval('2s')).toBe(2000)
  expect(viewingInterval('5s')).toBe(5000)
  expect(viewingInterval('0s')).toBe(1000)
  expect(viewingInterval('invalid')).toBe(1000)
})

it('plays the intervening states in order without resetting the timer on polls or prefetching an entire battle', async () => {
  const { result, rerender } = watch()
  rerender(battle(4))
  await advance(0)
  await advance(400)
  expect(request).toHaveBeenCalledWith('fight', 1, 1, expect.any(AbortSignal))
  expect(result.current.displayed!.state.tick).toBe(0)
  rerender(battle(8))
  await advance(600)
  expect(result.current.displayed!.state.tick).toBe(1)
  rerender(battle(300))
  for (let tick = 2; tick <= 4; tick++) {
    await advance()
    expect(result.current.displayed!.currentTick).toBe(tick)
  }
  expect(request).toHaveBeenCalledOnce()
  await advance()
  expect(request.mock.calls.map(args => args[2])).toEqual([1, 9])
  expect(result.current.displayed!.state.tick).toBe(5)
})

it('uses consecutive snapshots directly and holds both paused playback and duplicate ticks', async () => {
  const { result, rerender } = watch()
  rerender(battle(1))
  await advance(300)
  rerender(battle(1, { paused: true }))
  await advance(3000)
  expect(result.current.displayed!.currentTick).toBe(0)
  rerender(battle(1))
  await advance()
  expect(result.current.displayed!.currentTick).toBe(1)
  rerender(battle(1))
  await advance(2200)
  expect(result.current.behind).toBe(false)
  expect(request).not.toHaveBeenCalled()
})

it('drains a settled attempt across partial windows and reveals results only at the final tick', async () => {
  const { result, rerender } = watch()
  request.mockImplementation(async (_, attempt, from) => batch(from, 2, attempt))
  const final = battle(4, {
    status: 'completed',
    result: { reason: 'tick_limit', winnerFactionId: null, ticksRun: 4, factions: [] },
  })
  rerender(final)
  await advance(0)
  expect(result.current.displayed!.result).toBeNull()
  expect(result.current.displayed!.status).toBe('running')
  expect(result.current.displayed!.production).toBeUndefined()
  for (const tick of [1, 2, 3, 4]) {
    await advance()
    expect(result.current.displayed!.currentTick).toBe(tick)
  }
  expect(result.current.displayed).toBe(final)
  expect(result.current.active).toBe(false)
  expect(request.mock.calls.map(args => args[2])).toEqual([1, 3])
})

it('never shows ticks ahead of status even if a response races the engine', async () => {
  const { result, rerender } = watch()
  rerender(battle(2))
  await advance(0)
  await advance()
  await advance()
  await advance(5000)
  expect(result.current.displayed!.currentTick).toBe(2)
  rerender(battle(5))
  await advance()
  expect(result.current.displayed!.currentTick).toBe(3)
})

it.each([250, 2000])(
  'paces buffered playback of a direct Normal link at the engine interval of %i ms',
  async tickDurationMs => {
    const { result, rerender } = renderHook((run: BattleRun) => useSmoothSpectator(run), {
      initialProps: battle(10, { tickDurationMs }),
    })
    expect(result.current.active).toBe(false)
    act(() => result.current.toggle())
    rerender(battle(11, { tickDurationMs }))
    await advance(tickDurationMs - 1)
    expect(result.current.displayed!.currentTick).toBe(10)
    await advance(1)
    expect(result.current.displayed!.currentTick).toBe(11)
  },
)

it('supports joining and leaving buffered playback and ignores a late batch after going live', async () => {
  const { result, rerender } = watch(false)
  rerender(battle(5))
  expect(request).not.toHaveBeenCalled()
  act(() => result.current.toggle())
  let finish!: (data: ReturnType<typeof batch>) => void
  request.mockImplementationOnce(
    () =>
      new Promise(resolve => {
        finish = resolve
      }),
  )
  rerender(battle(9))
  expect(result.current.buffering).toBe(true)
  const revision = result.current.revision
  act(() => result.current.toggle())
  expect(request.mock.calls[0][3].aborted).toBe(true)
  finish(batch(6, 4))
  await advance(3000)
  expect(result.current.displayed!.currentTick).toBe(9)
  expect(result.current.revision).not.toBe(revision)
  expect(result.current.active).toBe(false)
})

it('drops the old queue on a requeue and starts the next attempt at its own snapshot', async () => {
  const { result, rerender, unmount } = watch()
  rerender(battle(8))
  await advance(0)
  rerender(battle(0, { status: 'queued' }))
  expect(result.current.active).toBe(false)
  rerender(battle(0, { attempt: 2 }))
  expect(result.current.revision).toBe(-2)
  await advance(3000)
  expect(result.current.displayed!.state.tick).toBe(0)
  rerender(battle(6, { attempt: 2 }))
  const signal = request.mock.lastCall![3]
  unmount()
  expect(signal.aborted).toBe(true)
})

it.each(['wrong attempt', 'empty', 'gap', 'error'])(
  'returns to live instead of guessing a missing frame on %s',
  async reason => {
    if (reason === 'error') request.mockRejectedValueOnce(new Error())
    else
      request.mockResolvedValueOnce(
        batch(reason === 'gap' ? 2 : 1, reason === 'empty' ? 0 : 1, reason === 'wrong attempt' ? 2 : 1),
      )
    const { result, rerender } = watch()
    rerender(battle(3))
    await advance(0)
    expect(result.current.active).toBe(false)
    expect(result.current.failed).toBe(true)
    expect(result.current.displayed!.currentTick).toBe(3)
    act(() => result.current.toggle())
    expect(result.current.failed).toBe(false)
  },
)

it('opens settled history immediately without a spectator request', () => {
  const final = battle(9, { status: 'completed' })
  const { result } = renderHook(() => useSmoothSpectator(final))
  expect(result.current.active).toBe(false)
  expect(result.current.displayed).toBe(final)
  expect(request).not.toHaveBeenCalled()
})

it.each(['running', 'completed'] as const)(
  'starts a freshly staged %s match from the opening even if the engine raced ahead',
  async status => {
    const first = battle(6, { status, spectatorTickMs: 250 })
    const { result } = renderHook(() => useSmoothSpectator(first, preference))
    expect(result.current.opening).toBe(true)
    await advance(0)
    expect(request.mock.calls[0][2]).toBe(0)
    expect(result.current.displayed!.currentTick).toBe(0)
    expect(result.current.frameInterval).toBe(250)
    for (let tick = 1; tick <= 6; tick++) {
      await advance(249)
      expect(result.current.displayed!.currentTick).toBe(tick - 1)
      await advance(1)
      expect(result.current.displayed!.currentTick).toBe(tick)
    }
    expect(result.current.displayed).toBe(first)
    expect(result.current.frameInterval).toBe(250)
  },
)

it('can leave the opening buffer without rewinding the engine when the request completes', async () => {
  let finish!: (data: ReturnType<typeof batch>) => void
  request.mockImplementationOnce(
    () =>
      new Promise(resolve => {
        finish = resolve
      }),
  )
  const first = battle(60, { status: 'completed' })
  const { result } = renderHook(() => useSmoothSpectator(first, preference))
  expect(result.current.opening).toBe(true)
  act(() => result.current.toggle())
  expect(request.mock.calls[0][3].aborted).toBe(true)
  finish(batch(0, 8))
  await advance()
  expect(result.current.opening).toBe(false)
  expect(result.current.displayed).toBe(first)
})

it('pauses the viewer while the engine finishes and scales the selected interval on resume', async () => {
  const { result, rerender } = watch()
  act(() => result.current.togglePause())
  rerender(battle(5, { spectatorTickMs: 500 }))
  await advance(3000)
  expect(result.current.displayed!.currentTick).toBe(0)
  expect(result.current.buffering).toBe(false)
  expect(result.current.exitLabel).toBe('Go live')
  rerender(battle(7, { status: 'completed', spectatorTickMs: 500 }))
  act(() => result.current.setSpeed(2))
  await advance(2000)
  expect(result.current.draining).toBe(true)
  expect(result.current.displayed!.currentTick).toBe(0)
  expect(result.current.exitLabel).toBe('Skip to results')
  act(() => result.current.togglePause())
  expect(result.current.frameInterval).toBe(250)
  await advance(249)
  expect(result.current.displayed!.currentTick).toBe(0)
  await advance(1)
  expect(result.current.displayed!.currentTick).toBe(1)
  act(() => result.current.setSpeed(0.5))
  await advance(999)
  expect(result.current.displayed!.currentTick).toBe(1)
  await advance(1)
  expect(result.current.displayed!.currentTick).toBe(2)
})

it('remembers going live for this history entry, including after the battle completes', async () => {
  const key = 'live-choice'
  const battleAtStart = battle(0)
  const first = renderHook(() => useSmoothSpectator(battleAtStart, preference, key))
  act(() => first.result.current.toggle())
  first.unmount()
  const end = battle(30, { status: 'completed' })
  const { result } = renderHook(() => useSmoothSpectator(end, preference, key))
  expect(result.current.displayed).toBe(end)
  expect(result.current.opening).toBe(false)
  expect(request).not.toHaveBeenCalled()
  sessionStorage.removeItem(key)
})

it('restores a paused viewer exactly at the latest tick and drops that position on a new attempt', async () => {
  const key = 'resume'
  const first = battle(8)
  sessionStorage.setItem(key, JSON.stringify({ attempt: 1, tick: 8, paused: true, speed: 4 }))
  const { result, rerender } = renderHook((live: BattleRun | null) => useSmoothSpectator(live, preference, key), {
    initialProps: null as BattleRun | null,
  })
  rerender(first)
  expect(request).not.toHaveBeenCalled()
  rerender(battle(11))
  await advance(1000)
  expect(result.current.displayed!.currentTick).toBe(8)
  expect(result.current.speed).toBe(4)
  expect(result.current.paused).toBe(true)
  rerender(battle(12, { attempt: 2 }))
  await advance(0)
  expect(request.mock.lastCall![2]).toBe(0)
  expect(result.current.displayed!.currentTick).toBe(0)
  expect(result.current.speed).toBe(1)
  expect(result.current.paused).toBe(false)
  sessionStorage.removeItem(key)
})

it.each([
  'bad json',
  '{"tick":-1}',
  '{"tick":3,"attempt":1,"paused":true,"speed":0}',
  '{"tick":40,"attempt":1,"paused":true,"speed":2}',
])('ignores an invalid viewing position %s', async saved => {
  const first = battle(5)
  sessionStorage.setItem('invalid', saved)
  const { result } = renderHook(() => useSmoothSpectator(first, preference, 'invalid'))
  await advance(0)
  expect(result.current.displayed!.currentTick).toBe(0)
  expect(result.current.paused).toBe(false)
  expect(result.current.speed).toBe(1)
  sessionStorage.removeItem('invalid')
})

it('still plays when the browser blocks session storage', async () => {
  const storage = vi.spyOn(window, 'sessionStorage', 'get').mockImplementation(() => {
    throw new Error('blocked')
  })
  try {
    const first = battle(5)
    const { result } = renderHook(() => useSmoothSpectator(first, preference, 'blocked'))
    await advance(0)
    await advance()
    expect(result.current.displayed!.currentTick).toBe(1)
  } finally {
    storage.mockRestore()
  }
})
