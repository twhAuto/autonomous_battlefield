import type { BattleMap } from '../api/battles'
import { point } from './frame'
import { countryside } from './settings'

export function variation(x: number, z: number) {
  const n = Math.sin(x * 125.77 + z * 97.18) * 43758.5
  return n - Math.floor(n)
}

function smooth(t: number) {
  const v = Math.min(1, Math.max(0, t))
  return v * v * (3 - 2 * v)
}

function noise(x: number, z: number) {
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
  const halfWidth = Math.sqrt(3) * (map.width + .5) / 2
  const halfDepth = .75 * map.height + .25
  const cx = halfWidth - Math.sqrt(3) / 2
  const cz = halfDepth - 1
  const edge = (x: number, z: number) => Math.max(Math.abs(x - cx) - halfWidth, Math.abs(z - cz) - halfDepth)

  function height(x: number, z: number) {
    const meadow = style.relief * (Math.sin(x * .32) * Math.cos(z * .38) + .54 * Math.sin(z * .47 + x * .19))
    const d = edge(x, z)
    if (d <= 0) return meadow
    const hills = 7 * smooth(d / 24) * noise(x / 13, z / 13)
    const peaks = style.ridgeHeight * smooth((d - 22) / 46) *
      (.22 + .72 * noise(x / 22, z / 22) + .26 * noise(x / 7, z / 7) + .1 * noise(x / 2, z / 2))
    return meadow + hills + peaks
  }

  const [a, b] = map.castleSpawns.map(point)
  const length = Math.hypot(b.x - a.x, b.z - a.z) || 1
  // A winding track between the keeps. This is a paint mask only.
  function track(x: number, z: number) {
    const along = ((x - a.x) * (b.x - a.x) + (z - a.z) * (b.z - a.z)) / length
    const across = ((x - a.x) * (b.z - a.z) - (z - a.z) * (b.x - a.x)) / length
    const bend = Math.sin(along * .51) * Math.sin(Math.PI * along / length)
    const dist = Math.min(Math.abs(across + bend), Math.abs(along - length * .5 + Math.sin(across * .46) * 1.6) * 1.65)
    return (1 - smooth((dist - .32) / .56)) * (1 - smooth(edge(x, z) / 9))
  }

  const grass = (x: number, z: number) => .67 * noise(x * .23, z * .23) + .33 * noise(x * .85, z * .85)
  return { cx, cz, halfWidth, halfDepth, edge, height, track, grass, style }
}

export type Terrain = ReturnType<typeof terrainFor>
