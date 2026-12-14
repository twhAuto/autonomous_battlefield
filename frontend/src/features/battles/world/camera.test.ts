import { expect, it, vi } from 'vitest'
import { MathUtils, Vector2, Vector3 } from 'three'
import { battlefieldCamera } from './camera'
import { cameraSettings, countryside } from './settings'
import { terrainFor } from './terrain'
import type { BattleMap } from '../api/battles'

const map: BattleMap = {
  kind: 'authored', width: 25, height: 17, rows: Array(17).fill('.'.repeat(25)),
  castleSpawns: [{ x: 2, y: 8 }, { x: 22, y: 8 }], economySites: [[], []],
}

it('fits both the near and far corners on wide and portrait screens', () => {
  const terrain = terrainFor(map)
  const view = battlefieldCamera(document.createElement('canvas'), terrain, vi.fn())
  for (const [width, height] of [[1280, 570], [390, 540]]) {
    view.resize(width, height)
    view.update()
    expect(view.camera.isPerspectiveCamera).toBe(true)
    for (const x of [0, terrain.cx * 2]) {
      for (const z of [0, terrain.cz * 2]) {
        const corner = new Vector3(x, terrain.height(x, z) + 2.6, z).project(view.camera)
        expect(Math.abs(corner.x)).toBeLessThan(1)
        expect(Math.abs(corner.y)).toBeLessThan(1)
      }
    }
  }
  view.dispose()
})

it('frames a soldier at ground level without exaggerating the nearest row', () => {
  const view = battlefieldCamera(document.createElement('canvas'), terrainFor(map), vi.fn())
  view.resize(1280, 570)
  view.ground()
  view.update()
  const focus = view.controls.getDistance()
  // A standing figure is about 1.5 world units high. Adjacent rows are 1.5 units apart.
  const screenFraction = (distance: number) => 1.5 / view.camera.getViewSize(distance, new Vector2()).y
  const center = screenFraction(focus)
  expect(center).toBeGreaterThan(.4)
  expect(center).toBeLessThan(.5)
  expect(screenFraction(focus - 1.5)).toBeLessThan(center * 1.5)
  view.dispose()
})

it('keeps the ground pivot and bearing when approaching, clamps pans and resets the overview', () => {
  const canvas = document.createElement('canvas')
  Object.defineProperties(canvas, { clientWidth: { value: 960 }, clientHeight: { value: 480 } })
  const terrain = terrainFor(map)
  const view = battlefieldCamera(canvas, terrain, vi.fn())
  const { controls, camera } = view
  view.resize(960, 480)
  view.update()
  const initial = camera.position.clone()
  const angle = controls.getPolarAngle()
  canvas.dispatchEvent(new KeyboardEvent('keydown', { code: 'ArrowRight', shiftKey: true }))
  view.update()
  expect(controls.getPolarAngle()).toBeCloseTo(angle)
  const bearing = controls.getAzimuthalAngle()
  expect(bearing).not.toBe(0)
  view.ground()
  view.update()
  expect(controls.getAzimuthalAngle()).toBeCloseTo(bearing)
  expect(controls.getPolarAngle()).toBeCloseTo(MathUtils.degToRad(90 - cameraSettings.ground.elevation))
  view.zoom(100)
  view.update()
  expect(controls.getDistance()).toBeCloseTo(cameraSettings.minDistance)
  controls.target.add(new Vector3(100, 0, -100))
  camera.position.add(new Vector3(100, 0, -100))
  controls.update()
  view.update()
  expect(controls.target.x).toBeCloseTo(terrain.cx * 2)
  expect(controls.target.z).toBeCloseTo(0)
  expect(controls.target.y).toBeCloseTo(terrain.height(terrain.cx * 2, 0) + cameraSettings.focusHeight)
  view.fit()
  view.update()
  expect(camera.position.distanceTo(initial)).toBeLessThan(.0001)
  view.dispose()
})

it('allows relief to change independently of the tracks and map boundaries', () => {
  const a = terrainFor(map)
  const b = terrainFor(map, { ...countryside, relief: 0 })
  expect(a.height(6, 4)).not.toBe(0)
  expect(b.height(6, 4)).toBe(0)
  expect(b.track(a.cx, a.cz)).toEqual(a.track(a.cx, a.cz))
  expect(b.edge(6, 4)).toBe(a.edge(6, 4))
  expect(b.height(200, 100)).toBeGreaterThan(0)
})
