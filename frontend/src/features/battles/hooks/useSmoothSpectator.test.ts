import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { getSpectatorFrames, type BattleRun, type BattleState } from '../api/battles'
import { useSmoothSpectator, viewingInterval } from './useSmoothSpectator'

vi.mock('../api/battles', () => ({ getSpectatorFrames: vi.fn() }))

const request = vi.mocked(getSpectatorFrames)
const preference = { smooth:true, interval:1000 }
function state(tick: number): BattleState {
  return { battleId:'fight', tick, factions:[], units:[], buildings:[] }
}
function battle(tick: number, changes: Partial<BattleRun> = {}): BattleRun {
  return { id:'fight', status:'running', paused:false, currentTick:tick, attempt:1, state:state(tick), ...changes } as BattleRun
}
function batch(from: number, length: number, attempt = 1) {
  return { battleId:'fight', attempt, states:Array.from({length},(_, i) => state(from+i)) }
}
async function advance(ms = 1000) {
  await act(async () => { await vi.advanceTimersByTimeAsync(ms) })
}
function watch(smooth = true) {
  return renderHook((live: BattleRun) => useSmoothSpectator(live,{...preference,smooth}), { initialProps:battle(0) })
}

beforeEach(() => {
  vi.useFakeTimers()
  request.mockReset().mockImplementation(async (_,attempt,from) => batch(from,8,attempt))
})
afterEach(() => vi.useRealTimers())

it('uses a slower display clock without changing the engine interval', () => {
  expect(viewingInterval('250ms')).toBe(1000)
  expect(viewingInterval('1s')).toBe(1200)
  expect(viewingInterval('2s')).toBe(2400)
  expect(viewingInterval('5s')).toBe(6000)
  expect(viewingInterval('invalid')).toBe(1200)
})

it('plays the intervening states in order without resetting the timer on polls or prefetching an entire battle', async () => {
  const { result, rerender } = watch()
  rerender(battle(4))
  await advance(0)
  await advance(400)
  expect(request).toHaveBeenCalledWith('fight',1,1,expect.any(AbortSignal))
  expect(result.current.displayed!.state.tick).toBe(0)
  rerender(battle(8))
  await advance(600)
  expect(result.current.displayed!.state.tick).toBe(1)
  rerender(battle(300))
  for (let tick=2; tick<=4; tick++) {
    await advance()
    expect(result.current.displayed!.currentTick).toBe(tick)
  }
  expect(request).toHaveBeenCalledOnce()
  await advance()
  expect(request.mock.calls.map(args => args[2])).toEqual([1,9])
  expect(result.current.displayed!.state.tick).toBe(5)
})

it('uses consecutive snapshots directly and holds both paused playback and duplicate ticks', async () => {
  const { result,rerender } = watch()
  rerender(battle(1))
  await advance(300)
  rerender(battle(1,{paused:true}))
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
  const {result,rerender} = watch()
  request.mockImplementation(async (_,attempt,from)=>batch(from,2,attempt))
  const final = battle(4,{status:'completed',result:{reason:'tick_limit',winnerFactionId:null,ticksRun:4,factions:[]}})
  rerender(final)
  await advance(0)
  expect(result.current.displayed!.result).toBeNull()
  expect(result.current.displayed!.status).toBe('running')
  expect(result.current.displayed!.production).toBeUndefined()
  for (const tick of [1,2,3,4]) {
    await advance()
    expect(result.current.displayed!.currentTick).toBe(tick)
  }
  expect(result.current.displayed).toBe(final)
  expect(result.current.active).toBe(false)
  expect(request.mock.calls.map(args => args[2])).toEqual([1,3])
})

it('never shows ticks ahead of status even if a response races the engine', async () => {
  const {result,rerender} = watch()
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

it('supports joining and leaving Smooth Spectator and ignores a late batch after going live', async () => {
  const {result,rerender} = watch(false)
  rerender(battle(5))
  expect(request).not.toHaveBeenCalled()
  act(()=>result.current.toggle())
  let finish!: (data: ReturnType<typeof batch>) => void
  request.mockImplementationOnce(() => new Promise(resolve=>{finish=resolve}))
  rerender(battle(9))
  expect(result.current.buffering).toBe(true)
  const revision = result.current.revision
  act(()=>result.current.toggle())
  expect(request.mock.calls[0][3].aborted).toBe(true)
  finish(batch(6,4))
  await advance(3000)
  expect(result.current.displayed!.currentTick).toBe(9)
  expect(result.current.revision).not.toBe(revision)
  expect(result.current.active).toBe(false)
})

it('drops the old queue on a requeue and starts the next attempt at its own snapshot', async () => {
  const {result,rerender,unmount} = watch()
  rerender(battle(8))
  await advance(0)
  rerender(battle(0,{status:'queued'}))
  expect(result.current.active).toBe(false)
  rerender(battle(0,{attempt:2}))
  expect(result.current.revision).toBe(-2)
  await advance(3000)
  expect(result.current.displayed!.state.tick).toBe(0)
  rerender(battle(6,{attempt:2}))
  const signal = request.mock.lastCall![3]
  unmount()
  expect(signal.aborted).toBe(true)
})

it.each(['wrong attempt','empty','gap','error'])('returns to live instead of guessing a missing frame on %s', async reason => {
  if (reason === 'error') request.mockRejectedValueOnce(new Error())
  else request.mockResolvedValueOnce(batch(reason==='gap'?2:1,reason==='empty'?0:1,reason==='wrong attempt'?2:1))
  const {result,rerender} = watch()
  rerender(battle(3))
  await advance(0)
  expect(result.current.active).toBe(false)
  expect(result.current.failed).toBe(true)
  expect(result.current.displayed!.currentTick).toBe(3)
  act(()=>result.current.toggle())
  expect(result.current.failed).toBe(false)
})

it('opens settled history immediately without a spectator request', () => {
  const final = battle(9,{status:'completed'})
  const {result} = renderHook(()=>useSmoothSpectator(final,preference))
  expect(result.current.active).toBe(false)
  expect(result.current.displayed).toBe(final)
  expect(request).not.toHaveBeenCalled()
})
