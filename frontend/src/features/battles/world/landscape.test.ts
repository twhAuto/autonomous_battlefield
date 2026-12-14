import { expect, it, vi } from 'vitest'
import { InstancedMesh, Scene } from 'three'
import type { BattleMap } from '../api/battles'
import { point } from './frame'
import { landscape } from './landscape'
import { countryside } from './settings'
import { terrainFor } from './terrain'

const map: BattleMap = {
  width: 7, height: 5, rows: ['.......','.f...f.','.......','..#..g.','.......'],
  castleSpawns: [{ x: 0, y: 2 }, { x: 6, y: 2 }], kind: 'authored', economySites: [[],[]],
}

it('paints a broken-in track across both castle sites without changing terrain height or map data', () => {
  const rows = map.rows.slice()
  const terrain = terrainFor(map)
  const swapped = terrainFor(map, { ...countryside, grassDensity: 0, treeDensity: 0, track: '#eeeecc' })
  for (const spawn of map.castleSpawns) {
    const { x, z } = point(spawn)
    expect(terrain.track(x,z)).toBeGreaterThan(.29)
    expect(terrain.track(x,z+2)).toBe(0)
    expect(terrain.height(x,z)).toBe(swapped.height(x,z))
  }
  expect(terrain.track(terrain.cx,terrain.cz+terrain.halfDepth+16)).toBe(0)
  expect(map.rows).toEqual(rows)
})

it('rebuilds the same landscape, hides fine grass at distance and releases static assets', () => {
  const scene = new Scene()
  const sample = () => {
    const land = landscape(scene,map,terrainFor(map))
    const meshes = scene.children.filter(n => n instanceof InstancedMesh)
    const data = meshes.map(m => [m.count, ...m.instanceMatrix.array.slice(0,16)])
    expect(meshes.every(m => m.count > 0)).toBe(true)
    land.detail(false)
    const grass = meshes.filter(m => !m.visible)
    expect(grass).toHaveLength(1)
    expect(grass[0].castShadow).toBe(false)
    land.detail(true)
    expect(grass[0].visible).toBe(true)
    const dispose = vi.spyOn(land.noise, 'dispose')
    land.dispose()
    expect(dispose).toHaveBeenCalledOnce()
    expect(scene.children).toHaveLength(0)
    return data
  }
  expect(sample()).toEqual(sample())
})

it('switches foliage on the same tree instances and disposes high-detail textures after returning to Low', () => {
  const scene = new Scene()
  const land = landscape(scene,map,terrainFor(map))
  const trees = scene.children.filter(n => n instanceof InstancedMesh)
  const simple = trees.map(tree => tree.geometry)
  land.detail(true, 'high')
  const detailed = trees.filter((tree,i) => tree.geometry !== simple[i])
  expect(detailed.length).toBeGreaterThanOrEqual(2)
  const maps = detailed.map(tree => tree.material.map)
  expect(maps.every(map => map.image.data.some((n: number, i: number) => i%4===3 && n===0))).toBe(true)
  const releases = maps.map(map => vi.spyOn(map, 'dispose'))
  land.detail(false, 'high')
  expect(detailed.map(tree => tree.material.map)).toEqual(maps)
  land.detail(true, 'low')
  trees.forEach((tree,i) => expect(tree.geometry).toBe(simple[i]))
  land.detail(true, 'high')
  detailed.forEach((tree,i) => expect(tree.material.map).toBe(maps[i]))
  land.detail(false, 'low')
  land.dispose()
  releases.forEach(dispose => expect(dispose).toHaveBeenCalledOnce())
})
