/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { MeshStandardMaterial, PerspectiveCamera, Scene, SkinnedMesh, Vector3, type Object3D } from 'three'
import { parseVanguard, vanguardLayer, type Motion } from './vanguard'

const bytes = new Uint8Array(readFileSync('src/features/battles/world/vanguard.glb')).buffer
const close = vi.fn()
const request = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  vi.stubGlobal('createImageBitmap', vi.fn(async () => ({ close })))
  vi.stubGlobal('fetch', request.mockResolvedValue({ ok: true, arrayBuffer: async () => bytes }))
})
afterEach(() => vi.unstubAllGlobals())

function setup() {
  const scene = new Scene()
  const camera = new PerspectiveCamera(38, 2)
  camera.position.set(0, .8, 5)
  camera.updateMatrixWorld()
  const redraw = vi.fn()
  const status = vi.fn()
  const layer = vanguardLayer(scene, redraw, status)
  const draw = (motion: Motion, phase: number, x = 0, color = '#69d2ff') =>
    layer.place(x, .5, 0, .3, color, motion, phase)
  return { scene, camera, redraw, status, layer, draw }
}

function cloth(root: Object3D) {
  for (const mesh of root.getObjectsByProperty('isSkinnedMesh', true)) {
    if (mesh instanceof SkinnedMesh && mesh.material instanceof MeshStandardMaterial && mesh.material.name === 'Faction') {
      return { geometry: mesh.geometry, skeleton: mesh.skeleton, material: mesh.material }
    }
  }
  throw new Error('Missing skinned faction cloth')
}

it('keeps the sword and faction shield attached to opposite hands throughout playback', async () => {
  const { scene, camera, redraw, layer, draw } = setup()
  layer.begin(camera, 600, 'high')
  draw('Idle', 0)
  await vi.waitFor(() => expect(redraw).toHaveBeenCalledOnce())
  draw('Idle', 0)
  const actor = scene.children[0]
  const meshes = actor.getObjectsByProperty('isSkinnedMesh', true).filter(mesh => mesh instanceof SkinnedMesh)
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
    layer.begin(camera, 600, 'high')
    draw(motion, .33)
    for (const { bone, anchor, rest } of props) {
      expect(bone.position).toEqual(anchor)
      expect(bone.quaternion.angleTo(rest)).toBeGreaterThan(.001)
    }
  }
  layer.dispose()
})

it('loads the bundled skeleton only when needed and samples independent characters without advancing a clock', async () => {
  const { scene, camera, redraw, status, layer, draw } = setup()
  layer.begin(camera, 600, 'low')
  expect(draw('Idle', 0)).toBe(false)
  layer.begin(camera, 80, 'auto')
  expect(draw('Idle', 0)).toBe(false)
  expect(request).not.toHaveBeenCalled()
  layer.begin(camera, 600, 'auto')
  expect(draw('Walk', .2)).toBe(false)
  expect(draw('Run', .1)).toBe(false)
  await vi.waitFor(() => expect(redraw).toHaveBeenCalledOnce())
  expect(status).toHaveBeenLastCalledWith('ready')
  expect(request).toHaveBeenCalledOnce()
  expect(draw('Walk', .2)).toBe(true)
  expect(draw('Run', .1, 1, '#ff6b55')).toBe(true)
  expect(draw('Idle', .3, 400)).toBe(true)
  expect(scene.children).toHaveLength(2)
  const [one, two] = scene.children
  const a = cloth(one)
  const b = cloth(two)
  expect(one.position).toEqual(new Vector3(0, .5, 0))
  expect(one.rotation.y).toBeCloseTo(.3)
  expect(a.geometry).toBe(b.geometry)
  expect(a.skeleton).not.toBe(b.skeleton)
  expect(a.material).not.toBe(b.material)
  expect(a.material.color.getHexString()).toBe('69d2ff')
  expect(b.material.color.getHexString()).toBe('ff6b55')
  const knee = one.getObjectByName('Knee1')!
  const walking = knee.quaternion.clone()
  for (const motion of ['Idle', 'Combat', 'Death'] as const) {
    layer.begin(camera, 600, 'high')
    draw(motion, .5)
    expect(knee.quaternion.equals(walking)).toBe(false)
    expect(two.visible).toBe(false)
  }
  layer.begin(camera, 600, 'high')
  draw('Walk', .2)
  expect(knee.quaternion.equals(walking)).toBe(true)
  expect(scene.children).toHaveLength(2)
  layer.dispose()
  expect(scene.children).toHaveLength(0)
  expect(close).toHaveBeenCalledOnce()
})

it('keeps the lightweight figure if the model cannot load and does not retry each frame', async () => {
  request.mockResolvedValueOnce({ ok: false })
  const { camera, layer, status, draw, redraw } = setup()
  layer.begin(camera, 600, 'high')
  draw('Idle', 0)
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith('unavailable'))
  expect(draw('Combat', .5)).toBe(false)
  expect(request).toHaveBeenCalledOnce()
  expect(redraw).not.toHaveBeenCalled()
  layer.dispose()
})

it('discards a decoded model when the viewer has already returned to 2D', async () => {
  const { camera, layer, status, draw, redraw } = setup()
  layer.begin(camera, 600, 'high')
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
  await expect(parseVanguard(changed)).rejects.toThrow('Incompatible Vanguard')
  expect(close).toHaveBeenCalledOnce()
})
