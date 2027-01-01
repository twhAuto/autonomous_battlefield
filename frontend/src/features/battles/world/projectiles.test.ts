import { expect, it, vi } from 'vitest'
import { Scene } from 'three'
import type { BattleUnit } from '../api/battles'
import { miniature } from './figures'
import type { Pose } from './frame'
import { Miniatures } from './miniatures'
import { drawAttack, flight } from './projectiles'
import timing from './shotTiming.json'

const { release, impact } = timing
const colors = '#123abc'
const flat = () => 0
const unit: BattleUnit = {
  id: 'a',
  type: 'ranger',
  position: { x: 1, y: 0 },
  factionId: 'blue',
  health: 20,
  maxHealth: 30,
  cost: 0,
  range: 3,
  movement: 1,
  speed: 4,
  attack: 11,
  defense: 2,
  vision: 4,
  readyAtTick: 0,
  attackOutcome: 'hit',
}
const firing = (type: string): Pose => ({
  entity: { ...unit, type },
  x: 1,
  z: 0,
  target: { x: 5, z: 0 },
  yaw: Math.PI / 2,
  stride: 0,
})

it.each([
  ['ranger', 'arrow'],
  ['crossbowman', 'bolt'],
  ['gunner', 'shot'],
  ['cannon', 'ball'],
  ['catapult', 'stone'],
  ['castle', 'arrow'],
  ['defense_tower', 'arrow'],
  ['watchtower', 'arrow'],
])('animates %s only from release to the recorded impact', (type, kind) => {
  const pose = firing(type)
  expect(flight(pose, release - 0.01, flat)).toBeUndefined()
  const start = flight(pose, release, flat)!
  const middle = flight(pose, (release + impact) / 2, flat)!
  expect(start.kind).toBe(kind)
  expect(middle.z).toBeCloseTo((start.z + 4) / 2)
  expect(middle.y).toBeGreaterThan((start.y + 0.78) / 2)
  expect(flight(pose, impact, flat)).toBeUndefined()
  const m = new Miniatures(new Scene(), flat)
  const put = vi.spyOn(m, 'put')
  drawAttack(m, pose, colors, 0.65)
  // One shaft, head and tail for arrows or a single moving mesh for a round.
  expect(put.mock.calls.filter(([shape]) => shape !== 'smoke')).toHaveLength(
    kind === 'arrow' || kind === 'bolt' ? 3 : 1,
  )
  put.mockClear()
  drawAttack(m, pose, colors, 1)
  expect(put.mock.calls.filter(([shape]) => shape === 'box')).toHaveLength(2)
  m.dispose()
})

it('ends a miss on the recorded terrain and leaves no flight or smoke on seek', () => {
  const pose = firing('cannon')
  pose.entity.attackOutcome = 'miss'
  const slope = (x: number) => x / 4
  const last = flight(pose, impact - 0.00001, slope)!
  expect(last.z).toBeCloseTo(4)
  expect(last.y).toBeCloseTo(1.06)
  const m = new Miniatures(new Scene(), slope)
  const put = vi.spyOn(m, 'put')
  drawAttack(m, pose, colors, release + 0.04)
  expect(put.mock.calls.map(([shape]) => shape)).toEqual(['spark', 'spark', 'smoke', 'smoke', 'stone'])
  put.mockClear()
  drawAttack(m, pose, colors, 1)
  expect(put.mock.calls.map(([shape]) => shape)).toEqual(['box', 'box'])
  put.mockClear()
  drawAttack(m, pose, colors, 0.05)
  drawAttack(m, { ...pose, target: undefined }, colors, 0.41)
  expect(put).not.toHaveBeenCalled()
  expect(flight({ ...pose, entity: { ...unit, type: 'striker', range: 1 } }, 0.5, flat)).toBeUndefined()
  m.dispose()
})

it.each(['ranger', 'catapult'])(
  'releases the %s miniature payload on the same frame as the moving projectile',
  type => {
    const m = new Miniatures(new Scene(), flat)
    const put = vi.spyOn(m, 'put')
    function payloadCount(t: number) {
      put.mockClear()
      miniature(m, type, colors, true, { swing: Math.sin(Math.PI * t), attack: t })
      return put.mock.calls.length
    }
    expect(payloadCount(release - 0.01)).toBe(payloadCount(release) + 1)
    expect(flight(firing(type), release, flat)).toBeDefined()
    m.dispose()
  },
)
