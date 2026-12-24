/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { MeshStandardMaterial, PerspectiveCamera, Scene, SkinnedMesh, Vector3, type Object3D } from 'three'
import timing from './shotTiming.json'
import { miniature } from './figures'
import { Miniatures } from './miniatures'
import { parseModel, modelLayer, type Motion } from './models'

const bytes = new Uint8Array(readFileSync('src/features/battles/world/vanguard.glb')).buffer
const close = vi.fn()
const request = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn(async () => ({ close })),
  )
  vi.stubGlobal('fetch', request.mockResolvedValue({ ok: true, arrayBuffer: async () => bytes }))
})
afterEach(() => vi.unstubAllGlobals())

function setup() {
  const scene = new Scene()
  const camera = new PerspectiveCamera(38, 2)
  camera.position.set(0, 0.8, 5)
  camera.updateMatrixWorld()
  const redraw = vi.fn()
  const status = vi.fn()
  const layer = modelLayer(scene, redraw, status)
  const draw = (motion: Motion, phase: number, x = 0, color = '#69d2ff') =>
    layer.place('vanguard', [x, 0.5, 0], 0.3, color, motion, phase)
  return { scene, camera, redraw, status, layer, draw }
}

function cloth(root: Object3D) {
  for (const mesh of root.getObjectsByProperty('isSkinnedMesh', true)) {
    if (
      mesh instanceof SkinnedMesh &&
      mesh.material instanceof MeshStandardMaterial &&
      mesh.material.name === 'Faction'
    ) {
      return { geometry: mesh.geometry, skeleton: mesh.skeleton, material: mesh.material }
    }
  }
  throw new Error('Missing skinned faction cloth')
}

it('keeps the sword and faction shield attached to opposite hands throughout playback', async () => {
  const { scene, camera, redraw, layer, draw } = setup()
  layer.begin(camera, 'high')
  draw('Idle', 0)
  await vi.waitFor(() => expect(redraw).toHaveBeenCalledOnce())
  draw('Idle', 0)
  const actor = scene.children[0]
  const meshes = actor.getObjectsByProperty('isSkinnedMesh', true).filter(mesh => mesh instanceof SkinnedMesh)
  expect(meshes).toHaveLength(2)
  expect(meshes[0].skeleton).toBe(meshes[1].skeleton)
  const props = [
    { name: 'Sword', hand: 'Hand-1', material: 'Harness' },
    { name: 'Shield', hand: 'Hand1', material: 'Faction' },
  ].map(({ name, hand, material }) => {
    const mesh = meshes.find(m => !Array.isArray(m.material) && m.material.name === material)!
    const bone = mesh.skeleton.getBoneByName(name)!
    expect(bone.parent).toBe(actor.getObjectByName(hand))
    const joint = mesh.skeleton.bones.indexOf(bone)
    const { index, attributes } = mesh.geometry
    expect(joint).toBeGreaterThanOrEqual(0)
    expect(index!.array.some((vertex: number) => attributes.skinIndex.getX(vertex) === joint)).toBe(true)
    return { bone, anchor: bone.position.clone(), rest: bone.quaternion.clone() }
  })
  for (const motion of ['Idle', 'Walk', 'Run', 'Combat', 'Death'] as const) {
    layer.begin(camera, 'high')
    draw(motion, 0.33)
    for (const { bone, anchor, rest } of props) {
      expect(bone.position).toEqual(anchor)
      expect(bone.quaternion.angleTo(rest)).toBeGreaterThan(0.001)
    }
  }
  layer.dispose()
})

it('loads the bundled skeleton only when needed and samples independent characters without advancing a clock', async () => {
  const { scene, camera, redraw, status, layer, draw } = setup()
  layer.begin(camera, 'low')
  expect(draw('Idle', 0)).toBe(false)
  expect(request).not.toHaveBeenCalled()
  layer.begin(camera, 'high')
  expect(draw('Walk', 0.2)).toBe(false)
  expect(draw('Run', 0.1)).toBe(false)
  await vi.waitFor(() => expect(redraw).toHaveBeenCalledOnce())
  expect(status).toHaveBeenLastCalledWith('ready')
  expect(request).toHaveBeenCalledOnce()
  expect(draw('Walk', 0.2)).toBe(true)
  expect(draw('Run', 0.1, 1, '#ff6b55')).toBe(true)
  expect(draw('Idle', 0.3, 400)).toBe(true)
  expect(scene.children).toHaveLength(2)
  const [one, two] = scene.children
  const a = cloth(one)
  const b = cloth(two)
  expect(one.position).toEqual(new Vector3(0, 0.5, 0))
  expect(one.rotation.y).toBeCloseTo(0.3)
  expect(a.geometry).toBe(b.geometry)
  expect(a.skeleton).not.toBe(b.skeleton)
  expect(a.material).not.toBe(b.material)
  expect(a.material.color.getHexString()).toBe('69d2ff')
  expect(b.material.color.getHexString()).toBe('ff6b55')
  const knee = one.getObjectByName('Knee1')!
  const walking = knee.quaternion.clone()
  for (const motion of ['Idle', 'Combat', 'Death'] as const) {
    layer.begin(camera, 'high')
    draw(motion, 0.5)
    expect(knee.quaternion.equals(walking)).toBe(false)
    expect(two.visible).toBe(false)
  }
  layer.begin(camera, 'high')
  draw('Walk', 0.2)
  expect(knee.quaternion.equals(walking)).toBe(true)
  expect(scene.children).toHaveLength(2)
  layer.begin(camera, 'low')
  expect(scene.children).toHaveLength(0)
  expect(draw('Idle', 0.3)).toBe(false)
  layer.begin(camera, 'high')
  expect(draw('Walk', 0.2)).toBe(true)
  expect(scene.children[0]).toBe(one)
  expect(request).toHaveBeenCalledOnce()
  layer.dispose()
  expect(scene.children).toHaveLength(0)
  expect(close).toHaveBeenCalledOnce()
})

it('keeps the lightweight figure if the model cannot load and does not retry each frame', async () => {
  request.mockResolvedValueOnce({ ok: false })
  const { camera, layer, status, draw, redraw } = setup()
  layer.begin(camera, 'high')
  draw('Idle', 0)
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith({ failed: ['vanguard'] }))
  expect(draw('Combat', 0.5)).toBe(false)
  expect(request).toHaveBeenCalledOnce()
  expect(redraw).not.toHaveBeenCalled()
  layer.dispose()
})

it('discards a decoded model when the viewer has already returned to 2D', async () => {
  const { camera, layer, status, draw, redraw } = setup()
  layer.begin(camera, 'high')
  draw('Idle', 0)
  layer.dispose()
  expect(request.mock.calls[0][1].signal.aborted).toBe(true)
  await vi.waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(status).toHaveBeenCalledTimes(1)
  expect(redraw).not.toHaveBeenCalled()
})

it('rejects an incompatible replacement without retaining its texture', async () => {
  const changed = bytes.slice(0)
  const buffer = Buffer.from(changed)
  buffer.write('Rest', buffer.indexOf('"Idle"') + 1)
  await expect(parseModel(changed)).rejects.toThrow('Incompatible replay')
  expect(close).toHaveBeenCalledOnce()
})

const roster = [
  'vanguard',
  'striker',
  'pikeman',
  'ranger',
  'herbalist',
  'scout',
  'engineer',
  'crossbowman',
  'gunner',
  'heavy_cavalry',
  'raider_cavalry',
  'battering_ram',
  'catapult',
  'cannon',
]

function serveRoster() {
  request.mockImplementation(async (url: string) => {
    const path = url.split('?')[0].split('/').pop()
    const file = path === 'vanguard.glb' ? path : 'units/' + path
    return {
      ok: true,
      arrayBuffer: async () => new Uint8Array(readFileSync('src/features/battles/world/' + file)).buffer,
    }
  })
}

it('keeps each type independently animated, tintable and reusable across seeks', async () => {
  serveRoster()
  const { layer, camera, scene, status } = setup()
  function render(motion: Motion, phase: number, color: string) {
    layer.begin(camera, 'high')
    return roster.map(type => layer.place(type, [0, 0, 0], 0, color, motion, phase))
  }
  expect(render('Idle', 0, '#69d2ff')).toEqual(roster.map(() => false))
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith('ready'))
  expect(render('Walk', 0.25, '#69d2ff')).toEqual(roster.map(() => true))
  const actors = [...scene.children]
  const walking = actors.map((actor, i) => {
    const { skeleton, material } = cloth(actor)
    expect(material.color.getHexString()).toBe('69d2ff')
    const type = roster[i]
    if (['catapult', 'battering_ram', 'cannon'].includes(type)) {
      expect(skeleton.getBoneByName('Wheel1_1')!.rotation.x).toBeCloseTo(Math.PI / 2)
      expect(skeleton.getBoneByName('Hips')).toBeUndefined()
    } else if (type.endsWith('cavalry')) {
      expect(skeleton.getBoneByName('Hips')!.parent?.name).toBe('Mount')
      expect(skeleton.getBoneByName('Hoof1_1')).toBeDefined()
    } else {
      expect(skeleton.getBoneByName('Foot1')).toBeDefined()
    }
    return skeleton.bones.map(bone => bone.quaternion.clone())
  })
  for (const motion of ['Run', 'Combat', 'Death'] as const) {
    render(motion, 0.54, '#ff6b55')
    actors.forEach((actor, i) => {
      const { skeleton, material } = cloth(actor)
      expect(material.color.getHexString()).toBe('ff6b55')
      expect(skeleton.bones.some((b, j) => !b.quaternion.equals(walking[i][j]))).toBe(true)
    })
  }
  render('Walk', 0.25, '#69d2ff')
  expect(scene.children).toHaveLength(roster.length)
  actors.forEach((actor, i) => {
    expect(cloth(actor).skeleton.bones.every((b, j) => b.quaternion.equals(walking[i][j]))).toBe(true)
  })
  expect(request).toHaveBeenCalledTimes(roster.length)
  layer.dispose()
  expect(close).toHaveBeenCalledTimes(roster.length)
  expect(scene.children).toHaveLength(0)
})

it('defers all requests in Low and isolates a missing type during High detail preloading', async () => {
  serveRoster()
  const { layer, camera, status, scene } = setup()
  const place = (type: string, x = 0) => layer.place(type, [x, 0, 0], 0, '#69d2ff', 'Idle', 0)
  layer.begin(camera, 'low')
  expect(place('unknown')).toBe(false)
  expect(place('ranger', 400)).toBe(false)
  expect(request).not.toHaveBeenCalled()
  request.mockResolvedValueOnce({ ok: false })
  layer.begin(camera, 'high')
  expect(place('ranger')).toBe(false)
  expect(place('heavy_cavalry', 400)).toBe(true)
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith({ failed: ['ranger'] }))
  expect(place('ranger')).toBe(false)
  expect(place('heavy_cavalry')).toBe(true)
  expect(scene.children[0].getObjectByName('Mount')).toBeDefined()
  expect(request).toHaveBeenCalledTimes(2)
  layer.dispose()
})

it('retains distinct faction-colored silhouettes in the instanced fallback for every unit', () => {
  const scene = new Scene()
  const brush = new Miniatures(scene, () => 0)
  const put = vi.spyOn(brush, 'put')
  const shapes = new Set<string>()
  for (const type of roster) {
    put.mockClear()
    brush.clear()
    brush.at(0, 0)
    miniature(brush, type, '#69d2ff', true)
    expect(put.mock.calls.some(([, tint]) => tint === '#69d2ff')).toBe(true)
    shapes.add(JSON.stringify(put.mock.calls.map(([shape, , ...geometry]) => [shape, ...geometry])))
  }
  expect(shapes.size).toBe(roster.length)
  brush.dispose()
})

it('synchronizes the drawn string, released payload and recoil with projectile time', async () => {
  serveRoster()
  const { layer, camera, scene, status } = setup()
  const sample = (phase: number) => {
    layer.begin(camera, 'high')
    for (const type of ['ranger', 'catapult', 'gunner', 'cannon', 'crossbowman']) {
      layer.place(type, [0, 0, 0], 0, '#69d2ff', 'Combat', phase)
    }
  }
  sample(0)
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith('ready'))
  sample(timing.release - 0.04)
  const [archer, catapult, gunner, cannon, crossbowman] = scene.children
  const draw = archer.getObjectByName('Draw')!
  const arrow = archer.getObjectByName('Arrow')!
  const payload = catapult.getObjectByName('Payload')!
  const barrel = cannon.getObjectByName('Crest')!
  const arms = [gunner, crossbowman].map(actor => actor.getObjectByName('Arm-1')!)
  const raised = arms.map(arm => arm.quaternion.clone())
  expect(draw.position.z).toBeLessThan(-0.29)
  expect(arrow.scale.x).toBe(1)
  expect(payload.scale.x).toBe(1)
  sample(timing.release)
  expect(arrow.scale.x).toBeLessThan(0.001)
  expect(payload.scale.x).toBeLessThan(0.001)
  sample(timing.release + 0.08)
  expect(draw.position.z).toBeCloseTo(0)
  expect(barrel.position.z).toBeLessThan(-0.1)
  arms.forEach((arm, i) => expect(arm.quaternion.angleTo(raised[i])).toBeGreaterThan(0.03))
  sample(1)
  expect(barrel.position.z).toBeCloseTo(0)
  layer.dispose()
})

it('keeps both soles planted through the full attack and resets the upper-body hit reaction on a seek', async () => {
  serveRoster()
  const { scene, camera, status, layer } = setup()
  const types = ['vanguard', 'striker', 'pikeman', 'ranger', 'gunner', 'crossbowman']
  const sample = (phase: number, hit = 0) => {
    layer.begin(camera, 'high')
    for (const type of types) layer.place(type, [0, 0, 0], 0, '#69d2ff', 'Combat', phase, hit)
    scene.updateMatrixWorld(true)
  }
  sample(0)
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith('ready'))
  sample(0)
  const feet = scene.children.flatMap(root => ['Foot1', 'Foot-1'].map(name => root.getObjectByName(name)!))
  const start = feet.map(foot => foot.matrixWorld.clone())
  const chest = scene.children[0].getObjectByName('Chest')!
  const rest = chest.quaternion.clone()
  for (let i = 0; i <= 64; i++) {
    sample(i / 64)
    feet.forEach((foot, j) => {
      const elements = foot.matrixWorld.elements
      const error = Math.max(...elements.map((n, k) => Math.abs(n - start[j].elements[k])))
      expect(error).toBeLessThan(0.002)
    })
  }
  expect(chest.quaternion.angleTo(rest)).toBeLessThan(0.001)
  sample(0.34)
  const windup = chest.quaternion.clone()
  sample(timing.melee)
  expect(chest.quaternion.angleTo(windup)).toBeGreaterThan(0.85)
  const strike = chest.quaternion.clone()
  sample(timing.melee, 0.8)
  expect(chest.quaternion.angleTo(strike)).toBeGreaterThan(0.15)
  const reaction = chest.quaternion.clone()
  sample(timing.melee, 0.8)
  expect(chest.quaternion.equals(reaction)).toBe(true)
  sample(timing.melee)
  expect(chest.quaternion.equals(strike)).toBe(true)
  layer.dispose()
})
