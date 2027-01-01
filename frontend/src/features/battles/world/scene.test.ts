// Keep real Three.js camera, controls, geometry, colors and scene buffers. Only
// replace the GPU boundary so these checks can exercise the renderer in jsdom.
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { DirectionalLight, InstancedMesh, type Camera, type Scene } from 'three'
import type { BattleMap, BattleState, BattleUnit } from '../api/battles'
import { createWorld } from './scene'
import { lighting } from './settings'

const gpu = vi.hoisted(() => ({ render: vi.fn(), dispose: vi.fn(), release: vi.fn() }))
vi.mock('three', async original => ({
  ...(await original<typeof import('three')>()),
  WebGLRenderer: class {
    shadowMap = {}
    setSize() {}
    setPixelRatio() {}
    setRenderTarget() {}
    render = gpu.render
    dispose = gpu.dispose
    forceContextLoss = gpu.release
  },
}))

const map: BattleMap = {
  width: 5,
  height: 3,
  rows: ['.f.g#', '.....', 'g....'],
  castleSpawns: [
    { x: 0, y: 0 },
    { x: 4, y: 1 },
  ],
  kind: 'authored',
  economySites: [[], []],
}
const colors = new Map([
  ['a', '#77ddff'],
  ['b', '#ff6055'],
])
const unit: BattleUnit = {
  id: 'r',
  type: 'ranger',
  factionId: 'a',
  health: 20,
  maxHealth: 30,
  cost: 0,
  range: 3,
  speed: 6,
  movement: 1,
  attack: 11,
  defense: 2,
  vision: 4,
  readyAtTick: 0,
  position: { x: 1, y: 1 },
  attackTargetId: 'v',
  attackTargetPosition: { x: 3, y: 1 },
  attackOutcome: 'hit',
}
const state: BattleState = {
  battleId: 'a',
  tick: 1,
  factions: [],
  units: [
    unit,
    {
      ...unit,
      id: 'v',
      type: 'vanguard',
      factionId: 'b',
      range: 1,
      position: { x: 3, y: 1 },
      attackTargetId: 'r',
      attackTargetPosition: unit.position,
      attackOutcome: 'miss',
    },
  ],
  buildings: [
    {
      id: 'c',
      type: 'castle',
      factionId: 'a',
      position: map.castleSpawns[0],
      health: 40,
      maxHealth: 100,
      cost: 0,
      defense: 3,
      vision: 4,
      income: 10,
    },
  ],
}
const first = { state, duration: 600, seekVersion: 0 }
const next = {
  ...first,
  state: {
    ...state,
    tick: 2,
    units: [{ ...unit, position: { x: 2, y: 1 }, movedFrom: unit.position }],
    unitDeaths: [{ id: 'v', type: 'vanguard', factionId: 'b', position: { x: 3, y: 1 } }],
  },
}
const reduced = Object.assign(new EventTarget(), { matches: false })
const disconnect = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  gpu.render.mockImplementation((_scene: Scene, camera: Camera) => camera.updateMatrixWorld())
  vi.useFakeTimers()
  reduced.matches = false
  vi.stubGlobal('matchMedia', () => reduced)
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      disconnect = disconnect
    },
  )
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

function mount() {
  const canvas = document.createElement('canvas')
  Object.defineProperties(canvas, { clientWidth: { value: 800 }, clientHeight: { value: 400 } })
  Object.defineProperty(canvas, 'getContext', { value: () => ({}) })
  const labels = document.createElement('div')
  labels.append(...Array.from({ length: 3 }, () => document.createElement('span')))
  const fail = vi.fn()
  const world = createWorld(canvas, labels, map, colors, fail)
  return { world, canvas, fail, marker: labels.children[1] as HTMLElement }
}

it('caches the landscape while a character moves and settles immediately on reduced motion', () => {
  const { world, marker, fail } = mount()
  world.show(first)
  const start = marker.style.transform
  world.show(next)
  vi.advanceTimersByTime(280)
  const moving = marker.style.transform
  expect(moving).not.toEqual(start)
  expect(new Set(gpu.render.mock.calls.map(call => call[0])).size).toBe(2)
  const terrain = gpu.render.mock.calls[0][0]
  expect(gpu.render.mock.calls.filter(call => call[0] === terrain)).toHaveLength(1)
  reduced.matches = true
  reduced.dispatchEvent(new Event('change'))
  const end = marker.style.transform
  expect(end).not.toEqual(moving)
  expect(vi.getTimerCount()).toBe(0)
  world.zoom(2)
  expect(marker.style.transform).not.toEqual(end)
  world.fit()
  expect(marker.style.transform).toEqual(end)
  world.show(first)
  world.show(next)
  expect(marker.style.transform).toEqual(end)
  expect(vi.getTimerCount()).toBe(0)
  expect(fail).not.toHaveBeenCalled()
  world.dispose()
})

it('relights the scenery and characters in place without restarting a movement', () => {
  const { world, marker, fail } = mount()
  world.show(first)
  world.show(next)
  vi.advanceTimersByTime(240)
  const before = marker.style.transform
  const [ground, actors] = gpu.render.mock.calls.slice(0, 2).map(call => call[0] as Scene)
  gpu.render.mockClear()
  world.setLighting('dawn')
  expect(gpu.render.mock.calls.map(call => call[0])).toEqual([ground, actors])
  for (const layer of [ground, actors]) {
    const sun = layer.children.find(child => child instanceof DirectionalLight)
    expect(sun?.color.getStyle()).toEqual(new DirectionalLight(lighting.dawn.sunlight).color.getStyle())
  }
  expect(marker.style.transform).toEqual(before)
  vi.advanceTimersByTime(400)
  expect(marker.style.transform).not.toEqual(before)
  expect(vi.getTimerCount()).toBe(0)
  world.ground()
  const sun = actors.children.find(child => child instanceof DirectionalLight)!
  expect(sun.castShadow).toBe(true)
  const shadowRadius = sun.shadow.camera.right
  const close = marker.style.transform
  world.setLighting('golden')
  expect(marker.style.transform).toBe(close)
  expect(sun.color.getStyle()).toBe(new DirectionalLight(lighting.golden.sunlight).color.getStyle())
  expect(actors.fog?.color).toEqual(ground.fog?.color)
  world.zoom(0.6)
  expect(sun.shadow.camera.right).toBeGreaterThan(shadowRadius)
  expect(fail).not.toHaveBeenCalled()
  world.dispose()
})

it('drops stale characters and gold after a seek and releases GPU resources on exit', () => {
  const { world, canvas, fail } = mount()
  world.show(first)
  const scene = gpu.render.mock.lastCall![0] as Scene
  const instances = () =>
    scene.children.filter(child => child instanceof InstancedMesh).reduce((sum, mesh) => sum + mesh.count, 0)
  expect(instances()).toBeGreaterThan(6)
  world.show(next)
  world.show(undefined)
  expect(vi.getTimerCount()).toBe(0)
  world.show({
    ...first,
    seekVersion: 1,
    state: {
      ...state,
      units: [],
      buildings: [],
      goldMines: [{ position: { x: 3, y: 0 }, reserve: 100, remaining: 0 }],
    },
  })
  expect(instances()).toBe(3) // One undepleted mine with three crystals.
  canvas.dispatchEvent(new Event('webglcontextlost'))
  expect(fail).toHaveBeenCalledOnce()
  world.dispose()
  canvas.dispatchEvent(new Event('webglcontextlost'))
  expect(fail).toHaveBeenCalledOnce()
  expect(instances()).toBe(0)
  expect(disconnect).toHaveBeenCalledOnce()
  expect(gpu.dispose).toHaveBeenCalledOnce()
  expect(gpu.release).toHaveBeenCalledOnce()
})

it('finishes the last castle collapse on automatic stop and skips it on direct seek', () => {
  const { world, fail } = mount()
  world.setDetail('low')
  world.show(first)
  const end = {
    ...first,
    final: true,
    state: { ...state, tick: 2, units: [], buildings: [{ ...state.buildings![0], health: 0 }] },
  }
  world.show(end)
  world.show({ ...end, duration: 0 })
  const scene = gpu.render.mock.lastCall![0] as Scene
  const count = () => scene.children.reduce((n, obj) => n + (obj instanceof InstancedMesh ? obj.count : 0), 0)
  const standing = count()
  vi.advanceTimersByTime(300)
  expect(count()).not.toBe(standing)
  vi.advanceTimersByTime(900)
  const ruins = count()
  expect(ruins).toBeLessThan(standing)
  expect(vi.getTimerCount()).toBe(0)
  world.show(first)
  world.show({ ...end, seekVersion: 1 })
  expect(count()).toBe(ruins)
  expect(vi.getTimerCount()).toBe(0)
  expect(fail).not.toHaveBeenCalled()
  world.dispose()
})
