import { expect, it, vi } from 'vitest'
import { ConeGeometry, InstancedMesh, Scene } from 'three'
import type { BattleBuilding, BattleState, BattleUnit } from '../api/battles'
import { showBuilding, showRuins, sitesFor } from './construction'
import { prepareFrame } from './frame'
import { modelLayer } from './models'
import { Miniatures } from './miniatures'
import { trail } from './particles'
import { drawAttack } from './projectiles'
import timing from './shotTiming.json'

const site: BattleBuilding = {
  id: 'keep',
  type: 'infirmary',
  factionId: 'a',
  health: 100,
  maxHealth: 100,
  cost: 0,
  income: 0,
  defense: 1,
  vision: 4,
  position: { x: 2, y: 0 },
}
const attacker: BattleUnit = {
  id: 'enemy',
  type: 'cannon',
  factionId: 'b',
  health: 80,
  maxHealth: 80,
  cost: 0,
  range: 5,
  speed: 4,
  movement: 1,
  attack: 11,
  defense: 2,
  vision: 4,
  readyAtTick: 0,
  position: { x: 0, y: 0 },
  attackTargetId: site.id,
  attackTargetPosition: site.position,
  attackOutcome: 'hit',
}
const state = (tick: number, buildings: BattleBuilding[], units: BattleUnit[] = []): BattleState => ({
  tick,
  battleId: 'battle',
  buildings,
  units,
  factions: [],
})
const empty = state(1, [])
const built = state(2, [site])
const damaged = state(3, [{ ...site, health: 24 }], [attacker])
const destroyed = state(4, [{ ...site, health: 0 }], [attacker])
const settled = { ...destroyed, tick: 5, units: [] }

function overview() {
  const scene = new Scene()
  const m = new Miniatures(scene, () => 0)
  const layer = modelLayer(scene, vi.fn(), vi.fn())
  vi.spyOn(layer, 'place').mockReturnValue(false)
  const put = vi.spyOn(m, 'put')
  const shapes = () => put.mock.calls.map(([shape]) => shape)
  return {
    scene,
    m,
    layer,
    put,
    shapes,
    dispose() {
      layer.dispose()
      m.dispose()
    },
  }
}

it('constructs only a new building observed on an adjacent frame, excluding castles and missing data', () => {
  const building = sitesFor(built, empty)
  expect(building.changes.get(site.id)?.kind).toBe('build')
  expect(sitesFor(built).changes.size).toBe(0)
  expect(sitesFor(built, { ...empty, buildings: null }).changes.size).toBe(0)
  expect(sitesFor(state(2, [{ ...site, type: 'castle' }]), empty).changes.size).toBe(0)
  expect(sitesFor(empty, built).ruins).toEqual([])
  const { scene, m, layer, put, shapes, dispose } = overview()
  const roofVisible = () =>
    scene.children.some(
      mesh => mesh instanceof InstancedMesh && mesh.geometry instanceof ConeGeometry && mesh.count > 0,
    )
  const draw = (t: number) =>
    showBuilding(m, layer, site, { x: 0, z: 0 }, '#cc2200', { tick: 2, progress: t, sites: building })
  draw(0.3)
  expect(shapes()).toContain('dust')
  expect(roofVisible()).toBe(false)
  put.mockClear()
  m.clear()
  draw(1)
  expect(shapes()).not.toContain('dust')
  expect(roofVisible()).toBe(true)
  dispose()
})

it('synchronizes damage and collapse with the hit, carries late debris once and clears it on seek or rebuild', () => {
  const damage = sitesFor(damaged, built)
  const collapse = sitesFor(destroyed, damaged, damage)
  const falling = sitesFor(settled, destroyed, collapse)
  expect(damage.changes.get(site.id)).toMatchObject({ kind: 'damage', start: timing.impact })
  expect(collapse.changes.get(site.id)).toMatchObject({ kind: 'collapse', start: timing.impact })
  expect(falling.changes.get(site.id)?.start).toBe(timing.impact - 1)
  expect(sitesFor({ ...settled, tick: 6 }, settled, falling).changes.size).toBe(0)
  expect(sitesFor(settled).changes.size).toBe(0)
  const replacement = state(6, [...settled.buildings!, { ...site, id: 'new' }])
  expect(sitesFor(replacement, settled, falling).ruins).toEqual([])

  const { m, layer, put, shapes, dispose } = overview()
  const building = damaged.buildings![0]
  showBuilding(m, layer, building, { x: 0, z: 0 }, '#cc2200', { tick: 3, progress: 0.4, sites: damage })
  expect(shapes()).not.toContain('smoke')
  showBuilding(m, layer, building, { x: 0, z: 0 }, '#cc2200', { tick: 3, progress: 0.98, sites: damage })
  expect(shapes()).toContain('smoke')
  expect(shapes()).toContain('ember')
  put.mockClear()
  showRuins(m, layer, collapse, new Map(), 4, 0.5)
  expect(shapes()).toContain('roof')
  expect(shapes()).not.toContain('dust')
  put.mockClear()
  showRuins(m, layer, falling, new Map(), 5, 0.3)
  expect(shapes()).toContain('dust')
  put.mockClear()
  showRuins(m, layer, sitesFor(settled), new Map(), 5, 1)
  expect(shapes()).not.toContain('roof')
  expect(shapes()).not.toContain('dust')
  expect(shapes()).toContain('stone')
  dispose()
})

it('keeps hit debris on the visible side of the structure and out of misses and paused frames', () => {
  const { m, put, shapes, dispose } = overview()
  const at = vi.spyOn(m, 'at')
  const pose = prepareFrame(destroyed, damaged)(0.9)[0]
  expect(pose.targetBuilding).toBe(true)
  drawAttack(m, pose, '#cc2200', 0.91)
  expect(shapes()).toContain('spark')
  expect(shapes()).toContain('dust')
  expect(at.mock.calls[0][0]).toBeLessThan(pose.target!.x)
  put.mockClear()
  drawAttack(m, { ...pose, entity: { ...attacker, attackOutcome: 'miss' } }, '#cc2200', 0.91)
  drawAttack(m, pose, '#cc2200', 1)
  expect(shapes()).not.toContain('spark')
  expect(shapes()).not.toContain('dust')
  dispose()
})

it('leaves deterministic dust on verified route segments and none after a discontinuity', () => {
  const unit = { ...attacker, type: 'raider_cavalry', attackTargetPosition: undefined }
  const next = { ...unit, position: { x: 1, y: 1 }, movementPath: [unit.position, { x: 1, y: 0 }, { x: 1, y: 1 }] }
  const frame = state(2, [], [next])
  const sample = prepareFrame(frame, state(1, [], [unit]))
  const { m, put, shapes, dispose } = overview()
  const at = vi.spyOn(m, 'at')
  trail(m, sample(0.72)[0], 0.72)
  expect(shapes()).toContain('dust')
  const first = [...at.mock.calls]
  expect(first.some(([x, z]) => x > 1 && z < 0.1)).toBe(true)
  expect(first.some(([, z]) => z > 0.1)).toBe(true)
  at.mockClear()
  trail(m, sample(0.72)[0], 0.72)
  expect(at.mock.calls).toEqual(first)
  put.mockClear()
  trail(m, prepareFrame(frame)(0.72)[0], 0.72)
  trail(m, sample(1)[0], 1)
  expect(put).not.toHaveBeenCalled()
  dispose()
})
