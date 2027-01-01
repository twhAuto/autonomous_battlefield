import { expect, it } from 'vitest'
import type { BattleState, BattleUnit } from '../api/battles'
import { canAnimate, living, point, prepareFrame } from './frame'

const start = { x: 0, y: 0 }
const bend = { x: 0, y: 1 }
const end = { x: 1, y: 1 }
const ranger: BattleUnit = {
  id: 'a:ranger:1',
  factionId: 'a',
  type: 'ranger',
  position: { x: 2, y: 0 },
  health: 20,
  maxHealth: 30,
  cost: 0,
  attack: 11,
  defense: 2,
  range: 3,
  speed: 6,
  movement: 1,
  vision: 4,
  readyAtTick: 0,
  attackTargetPosition: start,
  attackTargetId: 'b:scout:2',
}
const scout = {
  ...ranger,
  id: 'b:scout:2',
  type: 'scout',
  factionId: 'b',
  attackTargetPosition: undefined,
  position: start,
}
const prior: BattleState = { tick: 4, battleId: 'test', factions: [], buildings: null, units: [ranger, scout] }
const moving = { ...scout, position: end, movementPath: [start, bend, end] }
const next = { ...prior, tick: 5, units: [ranger, moving] }

it('animates only consecutive ticks in the same battle and playback pass', () => {
  const from = { state: prior, seekVersion: 0, duration: 600 }
  const to = { ...from, state: next }
  expect(canAnimate(from, to)).toBe(true)
  expect(canAnimate(undefined, to)).toBe(false)
  expect(canAnimate(to, to)).toBe(false)
  expect(canAnimate(from, { ...to, duration: 0 })).toBe(false)
  expect(canAnimate(from, { ...to, seekVersion: 1 })).toBe(false)
  expect(canAnimate(from, { ...to, state: { ...next, tick: 6 } })).toBe(false)
  expect(canAnimate(from, { ...to, state: { ...next, battleId: 'other' } })).toBe(false)
})

it('visits an odd-row turn and tracks the moving target irrespective of roster order', () => {
  const sample = prepareFrame(next, prior)
  expect(sample(0.5)[1].gait).toBe('Run')
  expect(sample(0)[1]).toMatchObject(point(start))
  expect(sample(0.5)[1]).toMatchObject({ x: Math.sqrt(3) / 2, z: 1.5 })
  expect(sample(0.5)[0].target).toEqual(point(bend))
  expect(sample(1)[1]).toMatchObject({ ...point(end), stride: 0 })
  expect(sample(0.1875)[1].stride).not.toEqual(0)
  expect(next.units[1].position).toEqual(end)
})

it('walks a single verified step and runs on consecutive steps, with no inferred movement on seek', () => {
  const one = { ...prior, units: [{ ...scout, position: bend, movementPath: [start, bend] }] }
  const two = { ...prior, units: [{ ...scout, position: end, movedFrom: bend }] }
  expect(prepareFrame(one, prior)(0.4)[0].gait).toBe('Walk')
  expect(prepareFrame(two, one)(0.4)[0].gait).toBe('Run')
  expect(prepareFrame(two)(0.4)[0].gait).toBeUndefined()
})

it('keeps a fixed miss on its hex and uses recorded coordinates for absent targets', () => {
  const fixed = prepareFrame(
    { ...next, units: [{ ...ranger, attackMode: 'position', attackOutcome: 'miss' }, moving] },
    prior,
  )
  expect(fixed(0.5)[0].target).toEqual(point(start))
  const state = { ...next, units: [ranger, { ...moving, health: 0 }] }
  expect(living(state)).toEqual([ranger])
  expect(prepareFrame(state, prior)(1)[0].target).toEqual(point(start))
  expect(living({ ...prior, units: null })).toEqual([])
})

it('snaps on a discontinuity, allowing only a proved adjacent legacy step', () => {
  const sample = (unit: BattleUnit) => prepareFrame({ ...next, units: [unit] }, prior)(0.5)[0]
  expect(sample({ ...scout, movedFrom: start, position: bend }).z).toBe(0.75)
  expect(sample({ ...scout, movedFrom: start, position: end })).toMatchObject(point(end))
  expect(sample({ ...moving, movementPath: [bend, end] })).toMatchObject(point(end))
  expect(sample({ ...moving, movementPath: [start, end] })).toMatchObject(point(end))
  expect(prepareFrame(next)(0)[1]).toMatchObject(point(end))
})

it('plays the hit reaction only on the recorded victim after contact and keeps the pair on their hexes', () => {
  const attack = { ...ranger, type: 'vanguard', range: 1, attackOutcome: 'hit' as const }
  const sample = prepareFrame({ ...prior, units: [attack, scout] })
  for (const t of [0, 0.32, 0.55, 0.63, 0.8, 1]) {
    const [one, two] = sample(t)
    expect(one).toMatchObject(point(attack.position))
    expect(two).toMatchObject(point(scout.position))
    expect(one.reaction).toBeUndefined()
    if (t > 0.56 && t < 1) expect(two.reaction).toBeGreaterThan(0)
    else expect(two.reaction).toBeUndefined()
  }
  const miss = prepareFrame({ ...prior, units: [{ ...attack, attackOutcome: 'miss' }, scout] })
  expect(miss(0.63)[1].reaction).toBeUndefined()
})

it('plays a gait cycle per recorded route segment', () => {
  const sample = prepareFrame(next, prior)
  expect(sample(0.2)[1].gaitPhase).toBeCloseTo(0.4)
  expect(sample(0.7)[1].gaitPhase).toBeCloseTo(0.4)
  expect(sample(1)[1].gaitPhase).toBe(1)
})
