import { expect, it, vi } from 'vitest'
import { type InstancedMesh, Matrix4, PerspectiveCamera, Scene, Vector3 } from 'three'
import type { BattleState, BattleUnit } from '../api/battles'
import { drawPieces } from './army'
import { prepareFrame } from './frame'
import { Miniatures } from './miniatures'
import { modelLayer } from './models'
import timing from './shotTiming.json'

const attacker: BattleUnit = {
  id: 'a',
  factionId: 'a',
  type: 'vanguard',
  position: { x: 3, y: 1 },
  health: 20,
  maxHealth: 70,
  cost: 0,
  speed: 4,
  movement: 1,
  range: 1,
  attack: 9,
  defense: 7,
  vision: 4,
  readyAtTick: 0,
  attackTargetPosition: { x: 4, y: 1 },
  attackOutcome: 'hit',
}
const state: BattleState = { battleId: 'duel', tick: 2, units: [attacker], buildings: [], factions: [] }

it('keeps local offsets and dimensions distinct when placing a rotated piece on raised ground', () => {
  const scene = new Scene()
  const brush = new Miniatures(scene, () => 2)
  brush.at(10, 20, Math.PI / 2, 0, 0, 3)
  brush.put('box', '#ffffff', [1, 3, 4], [0.25, 0.5, 0.75])
  brush.put('box', '#ffffff', [1, 4, 4], [1, 1, 1])
  brush.commit()
  const mesh = scene.children[0] as InstancedMesh
  expect(mesh.count).toBe(1)
  const transform = new Matrix4()
  mesh.getMatrixAt(0, transform)
  expect(new Vector3().setFromMatrixPosition(transform).toArray()).toEqual([14, 5, 19])
  expect(new Vector3().setFromMatrixScale(transform).toArray()).toEqual([0.25, 0.5, 0.75])
  brush.dispose()
})

it.each(['high', 'low'] as const)('keeps the %s attack pivot fixed through contact and recovery', detail => {
  const scene = new Scene()
  const camera = new PerspectiveCamera(38, 2)
  const models = modelLayer(scene, vi.fn(), vi.fn())
  const place = vi.spyOn(models, 'place').mockReturnValue(detail === 'high')
  const brush = new Miniatures(scene, () => 0.3)
  const at = vi.spyOn(brush, 'at')
  const sample = prepareFrame(state)
  const { x, z, yaw } = sample(0)[0]
  for (const t of [0, 0.3, timing.melee, 0.68, 0.83, 1]) {
    models.begin(camera, detail)
    drawPieces(brush, models, sample(t), state, new Map([['a', '#69d2ff']]), t)
    expect(place.mock.lastCall?.slice(0, 3)).toEqual(['vanguard', [x, 0.3, z], yaw])
    if (detail === 'low') expect(at.mock.calls.find(call => call[4] === -0.115)?.slice(0, 3)).toEqual([x, z, yaw])
    at.mockClear()
  }
  brush.dispose()
  models.dispose()
})
