import type { BattleMap } from '../api/battles'
import { point } from './frame'
import { countryside } from './settings'

// Ordered seeds let the same tile vary independently in shape, color and yaw.
export function variation(first: number, second: number) {
  const n = Math.sin(first * 125.77 + second * 97.18) * 43758.5
  return n - Math.floor(n)
}

function smooth(t: number) {
  const v = Math.min(1, Math.max(0, t))
  return v * v * (3 - 2 * v)
}

export function noise(x: number, z: number) {
  const i = Math.floor(x)
  const j = Math.floor(z)
  const u = smooth(x - i)
  const v = smooth(z - j)
  const a = variation(i, j) * (1 - u) + variation(i + 1, j) * u
  const b = variation(i, j + 1) * (1 - u) + variation(i + 1, j + 1) * u
  return a * (1 - v) + b * v
}

// Keep the playable area gently rolling. The much steeper hills beyond it
// are scenery only and never change pathfinding, sight or authored positions.
export function terrainFor(map: BattleMap, style = countryside) {
  const halfWidth = (Math.sqrt(3) * (map.width + 0.5)) / 2
  const halfDepth = 0.75 * map.height + 0.25
  const cx = halfWidth - Math.sqrt(3) / 2
  const cz = halfDepth - 1
  const edge = (x: number, z: number) => Math.max(Math.abs(x - cx) - halfWidth, Math.abs(z - cz) - halfDepth)

  function height(x: number, z: number) {
    const meadow = style.relief * (Math.sin(x * 0.32) * Math.cos(z * 0.38) + 0.54 * Math.sin(z * 0.47 + x * 0.19))
    const d = edge(x, z)
    if (d <= 0) return meadow
    const hills = 7 * smooth(d / 24) * noise(x / 13, z / 13)
    const peaks =
      style.ridgeHeight *
      smooth((d - 22) / 46) *
      (0.22 + 0.72 * noise(x / 22, z / 22) + 0.26 * noise(x / 7, z / 7) + 0.1 * noise(x / 2, z / 2))
    return meadow + hills + peaks
  }

  const [a, b] = map.castleSpawns.map(point)
  const length = Math.hypot(b.x - a.x, b.z - a.z) || 1
  // A winding track between the keeps. This is a paint mask only.
  function track(x: number, z: number) {
    const along = ((x - a.x) * (b.x - a.x) + (z - a.z) * (b.z - a.z)) / length
    const across = ((x - a.x) * (b.z - a.z) - (z - a.z) * (b.x - a.x)) / length
    const bend = Math.sin(along * 0.51) * Math.sin((Math.PI * along) / length)
    const main = Math.abs(across + bend)
    const fork = Math.abs(along - length * 0.5 + Math.sin(across * 0.46) * 1.6)
    const grit = noise(x * 2.6, z * 2.6) - 0.5
    const dist = Math.min(main, fork * 1.53) + 0.113 * grit
    const width = 0.78 + 0.36 * noise(x * 0.56, z * 0.56)
    const shoulder = 1 - smooth((dist / width - 0.46) / 0.51)
    const rut = 1 - smooth(Math.abs(dist / width - 0.356) / 0.22)
    const center = 0.32 * smooth((0.24 - dist) / 0.21) * noise(x * 0.91, z * 0.91)
    return Math.min(1, shoulder * (0.73 + 0.27 * rut - center + 0.18 * grit)) * (1 - smooth(edge(x, z) / 9))
  }

  const grass = (x: number, z: number) =>
    0.52 * noise(x * 0.19, z * 0.19) + 0.31 * noise(x * 0.87, z * 0.87) + 0.17 * noise(x * 2.73, z * 2.73)
  return { cx, cz, halfWidth, halfDepth, edge, height, track, grass, style }
}

export type Terrain = ReturnType<typeof terrainFor>
