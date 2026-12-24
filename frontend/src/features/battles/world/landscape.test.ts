import { expect, it, vi } from 'vitest'
import { InstancedMesh, Scene } from 'three'
import type { BattleMap } from '../api/battles'
import { point } from './frame'
import { landscape } from './landscape'
import { countryside } from './settings'
import { terrainFor } from './terrain'

const map: BattleMap = {
  width: 7,
  height: 5,
  rows: ['.......', '.f...f.', '.......', '..#..g.', '.......'],
  castleSpawns: [
    { x: 0, y: 2 },
    { x: 6, y: 2 },
  ],
  kind: 'authored',
  economySites: [[], []],
}

it('paints a broken-in track across both castle sites without changing terrain height or map data', () => {
  const rows = map.rows.slice()
  const terrain = terrainFor(map)
  const swapped = terrainFor(map, { ...countryside, grassDensity: 0, treeDensity: 0, track: '#eeeecc' })
  for (const spawn of map.castleSpawns) {
    const { x, z } = point(spawn)
    expect(terrain.track(x, z)).toBeGreaterThan(0.29)
    expect(terrain.track(x, z + 2)).toBe(0)
    expect(terrain.height(x, z)).toBe(swapped.height(x, z))
  }
  expect(terrain.track(terrain.cx, terrain.cz + terrain.halfDepth + 16)).toBe(0)
  expect(map.rows).toEqual(rows)
})

it('rebuilds the same landscape, hides fine grass at distance and releases static assets', () => {
  const scene = new Scene()
  const sample = () => {
    const land = landscape(scene, map, terrainFor(map))
    const meshes = scene.children.filter(n => n instanceof InstancedMesh)
    const data = meshes.map(m => [m.count, ...m.instanceMatrix.array.slice(0, 16)])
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
  const land = landscape(scene, map, terrainFor(map))
  const trees = scene.children.filter(n => n instanceof InstancedMesh)
  const simple = trees.map(tree => tree.geometry)
  land.detail(true, 'high')
  const detailed = trees.filter((tree, i) => tree.geometry !== simple[i])
  expect(detailed.length).toBeGreaterThanOrEqual(2)
  const maps = detailed.map(tree => tree.material.map)
  expect(maps.every(map => map.image.data.some((n: number, i: number) => i % 4 === 3 && n === 0))).toBe(true)
  const releases = maps.map(map => vi.spyOn(map, 'dispose'))
  land.detail(false, 'high')
  expect(detailed.map(tree => tree.material.map)).toEqual(maps)
  land.detail(true, 'low')
  trees.forEach((tree, i) => expect(tree.geometry).toBe(simple[i]))
  land.detail(true, 'high')
  detailed.forEach((tree, i) => expect(tree.material.map).toBe(maps[i]))
  land.detail(false, 'low')
  land.dispose()
  releases.forEach(dispose => expect(dispose).toHaveBeenCalledOnce())
})

/** The map edges that a point lies clearly beyond. */
function edgesPassed(terrain: ReturnType<typeof terrainFor>, x: number, z: number) {
  const edges: string[] = []
  if (Math.abs(x - terrain.cx) > terrain.halfWidth + 2) edges.push(x < terrain.cx ? 'west' : 'east')
  if (Math.abs(z - terrain.cz) > terrain.halfDepth + 2) edges.push(z < terrain.cz ? 'north' : 'south')
  return edges
}

it('continues dense terrain and grass past every map edge before thinning out', () => {
  const scene = new Scene()
  const terrain = terrainFor(map)
  const land = landscape(scene, map, terrain)
  const { position, uv } = land.surface.attributes
  const { widthSegments, heightSegments } = land.surface.parameters
  const columns = widthSegments + 1
  const center = (columns * heightSegments) / 2 + widthSegments / 2
  for (const sign of [-1, 1]) {
    for (const stride of [1, columns]) {
      const read = (i: number) => (stride === 1 ? position.getX(i) : position.getZ(i))
      const edge = stride === 1 ? terrain.cx + sign * terrain.halfWidth : terrain.cz + sign * terrain.halfDepth
      let i = center
      while (sign * (read(i) - edge) < -0.001) i += sign * stride
      expect(read(i)).toBeCloseTo(edge)
      const first = i
      while (sign * (read(i) - edge) < 5) {
        const next = i + sign * stride
        expect(Math.abs(read(next) - read(i))).toBeLessThan(0.28)
        i = next
      }
      const tex = stride === 1 ? uv.getX.bind(uv) : uv.getY.bind(uv)
      expect((tex(i) - tex(first)) / (read(i) - read(first))).toBeCloseTo(
        (tex(first) - tex(center)) / (read(first) - read(center)),
      )
    }
  }
  land.detail(false)
  const grass = scene.children.find(n => n instanceof InstancedMesh && !n.visible) as InstancedMesh
  const edges = new Set<string>()
  const a = grass.instanceMatrix.array
  for (let i = 0; i < grass.count; i++) {
    const x = a[i * 16 + 12],
      z = a[i * 16 + 14]
    expect(terrain.edge(x, z)).toBeLessThan(9)
    for (const edge of edgesPassed(terrain, x, z)) edges.add(edge)
  }
  expect(edges.size).toBe(4)
  land.dispose()
})
