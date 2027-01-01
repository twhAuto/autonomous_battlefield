/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { afterEach, expect, it, vi } from 'vitest'
import { Mesh, MeshStandardMaterial, PerspectiveCamera, Scene, type Object3D } from 'three'
import type { BattleBuilding, BattleState } from '../api/battles'
import { drawPieces } from './army'
import { buildingFigure } from './buildings'
import { prepareFrame } from './frame'
import { Miniatures } from './miniatures'
import { modelLayer, parseModel } from './models'
import { buildingUrls } from './settings'

const buildings: BattleBuilding['type'][] = [
  'castle',
  'defense_tower',
  'outpost',
  'archery_range',
  'barracks',
  'stables',
  'infirmary',
  'economy',
  'siege_workshop',
]
const blue = '#69d2ff'
const red = '#ff6b55'

function file(name: string) {
  return new Uint8Array(readFileSync('src/features/battles/world/buildings/' + name + '.glb')).buffer
}

function faction(root: Object3D) {
  for (const item of root.getObjectsByProperty('isMesh', true)) {
    if (item instanceof Mesh && item.material instanceof MeshStandardMaterial && item.material.name === 'Faction') {
      return { geometry: item.geometry, color: item.material.color.getHexString() }
    }
  }
  throw new Error('No faction surface')
}

function setup() {
  const status = vi.fn()
  const close = vi.fn()
  const request = vi.fn(async (url: string) => {
    const type = [...buildingUrls].find(([, path]) => path === url)?.[0]
    if (!type) throw new Error('Unexpected asset')
    return { ok: true, arrayBuffer: async () => file(type) }
  })
  vi.stubGlobal(
    'createImageBitmap',
    vi.fn(async () => ({ close })),
  )
  vi.stubGlobal('fetch', request)
  const scene = new Scene()
  const camera = new PerspectiveCamera(38, 2)
  camera.position.set(0, 1, 6)
  camera.updateMatrixWorld()
  const layer = modelLayer(scene, vi.fn(), status)
  return { scene, camera, layer, request, status, close }
}

afterEach(() => vi.unstubAllGlobals())

it('shares static geometry per building, keeps faction colors separate and clears obsolete models on seek', async () => {
  const { scene, camera, layer, request, status, close } = setup()
  const draw = () => buildings.flatMap(type => [blue, red].map(color => layer.place(type, [0, 0.31, 0], 0, color)))
  layer.begin(camera, 'low')
  expect(draw().some(Boolean)).toBe(false)
  expect(request).not.toHaveBeenCalled()
  layer.begin(camera, 'high')
  expect(draw().some(Boolean)).toBe(false)
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith('ready'))
  expect(draw().every(Boolean)).toBe(true)
  expect(request).toHaveBeenCalledTimes(buildings.length)
  buildings.forEach((type, i) => {
    const one = scene.children[2 * i],
      two = scene.children[2 * i + 1]
    expect(one.getObjectByName(type)).toBeDefined()
    expect(one.getObjectsByProperty('isSkinnedMesh', true)).toHaveLength(0)
    expect(one.position.y).toBe(0.31)
    expect(one.scale.x).toBe(1)
    expect(faction(one).geometry).toBe(faction(two).geometry)
    expect(faction(one).color).toBe(blue.slice(1))
    expect(faction(two).color).toBe(red.slice(1))
  })
  layer.begin(camera, 'high')
  layer.place('castle', [0, 0, 0], 0, red)
  expect(scene.children.filter(obj => obj.visible)).toHaveLength(1)
  expect(faction(scene.children[0]).color).toBe(red.slice(1))
  layer.dispose()
  expect(scene.children).toHaveLength(0)
  expect(close).toHaveBeenCalledTimes(buildings.length)
})

it('uses the tower asset for legacy Watchtower and keeps the structure fixed when the shot changes direction', async () => {
  const { scene, camera, layer, request, status } = setup()
  const brush = new Miniatures(new Scene(), () => 0)
  const state: BattleState = {
    tick: 14,
    battleId: 'a',
    factions: [],
    units: [],
    buildings: [
      {
        id: 'watch',
        type: 'watchtower',
        factionId: 'a',
        position: { x: 0, y: 0 },
        attackTargetPosition: { x: 2, y: 0 },
        attackOutcome: 'hit',
        range: 3,
        health: 100,
        maxHealth: 100,
        cost: 0,
        defense: 2,
        vision: 3,
        income: 0,
      },
    ],
  }
  const poses = prepareFrame(state)(0.65)
  function draw() {
    layer.begin(camera, 'high')
    drawPieces(brush, layer, poses, state, new Map([['a', blue]]), 0.65)
  }
  draw()
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith('ready'))
  const put = vi.spyOn(brush, 'put')
  draw()
  expect(request).toHaveBeenCalledOnce()
  expect(scene.children[0].getObjectByName('defense_tower')).toBeDefined()
  expect(scene.children[0].rotation.y).toBe(0)
  expect(poses[0].yaw).toBeCloseTo(Math.PI / 2)
  expect(put.mock.calls.map(([shape]) => shape)).toEqual(['shade', 'box', 'cone', 'gem'])
  layer.dispose()
  brush.dispose()
})

it('uses a distinct fallback silhouette and visible faction color for each building', () => {
  const brush = new Miniatures(new Scene(), () => 0)
  const put = vi.spyOn(brush, 'put')
  const shapes = new Set<string>()
  for (const type of buildings) {
    put.mockClear()
    brush.clear()
    brush.at(0, 0)
    buildingFigure(brush, type, blue)
    expect(put.mock.calls.some(([, tint]) => tint === blue)).toBe(true)
    shapes.add(JSON.stringify(put.mock.calls.map(([shape, , ...geometry]) => [shape, ...geometry])))
  }
  expect(shapes.size).toBe(buildings.length)
  brush.dispose()
})

it('keeps a failed building on its own fallback and enforces character clips for units', async () => {
  const { scene, camera, layer, request, status } = setup()
  request.mockRejectedValueOnce(new Error('Missing castle'))
  layer.begin(camera, 'high')
  const draw = (name: string) => layer.place(name, [0, 0, 0], 0, blue)
  draw('castle')
  draw('barracks')
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith({ failed: ['castle'] }))
  expect(draw('castle')).toBe(false)
  expect(draw('barracks')).toBe(true)
  expect(scene.children).toHaveLength(1)
  expect(request).toHaveBeenCalledTimes(2)
  await expect(parseModel(file('barracks'))).rejects.toThrow('Incompatible replay model')
  layer.dispose()
})

it('isolates construction, flag motion and damage on pooled structures and resets them on reuse', async () => {
  const { layer, camera, scene, status } = setup()
  layer.begin(camera, 'high')
  layer.place('castle', [0, 0.31, 0], 0, blue)
  await vi.waitFor(() => expect(status).toHaveBeenLastCalledWith('ready'))
  layer.place('castle', [0, 0.31, 0], 0, blue, { ceiling: 0.63, tilt: 0.12, flutter: 0.72, soot: 0.9 })
  layer.place('castle', [1, 0, 0], 0, red)
  const mesh = (actor: Object3D) =>
    actor.getObjectsByProperty('isMesh', true).find(n => n instanceof Mesh && n.material.name === 'Harness') as Mesh
  const [a, b] = scene.children.map(mesh)
  expect(a.geometry).toBe(b.geometry)
  const first = a.material as MeshStandardMaterial
  const second = b.material as MeshStandardMaterial
  expect(first.clippingPlanes![0].constant).toBeCloseTo(0.94)
  expect(first.color.r).toBeLessThan(second.color.r)
  const index = a.morphTargetDictionary!.FlagFlutter
  expect(a.morphTargetInfluences![index]).toBeCloseTo(0.72)
  expect(b.morphTargetInfluences![index]).toBe(0)
  layer.begin(camera, 'high')
  layer.place('castle', [0, 0, 0], 0, red)
  expect(first.clippingPlanes![0].constant).toBeGreaterThan(3)
  expect(first.color.r).toBe(second.color.r)
  expect(a.morphTargetInfluences![index]).toBe(0)
  expect(scene.children[0].rotation.x).toBe(0)
  layer.dispose()
})
