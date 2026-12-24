import {
  BufferAttribute,
  Color,
  DataTexture,
  LinearFilter,
  LinearMipmapLinearFilter,
  Mesh,
  MeshLambertMaterial,
  PlaneGeometry,
  RepeatWrapping,
  type Scene,
} from 'three'
import type { BattleMap } from '../api/battles'
import { canopy } from './canopy'
import type { UnitDetail } from './settings'
import { point } from './frame'
import { Miniatures } from './miniatures'
import { crown, fir, scatter, tuft } from './vegetation'
import { type Terrain, variation } from './terrain'

// A repeatable grain texture supplies fine ground detail and the noise source
// for the cloud layer. Generating it locally keeps replay self-contained.
function grain() {
  const size = 256
  const bytes = new Uint8Array(size * size * 4)
  for (let i = 0; i < size * size; i++) {
    const v = 133 + 113 * variation(i, 9)
    bytes.set([v, v, v, 255], i * 4)
  }
  // Fine, overlapping grass fibres wrap at the edge of the texture. The
  // unmodified alpha channel stays opaque on rutted ground and on slopes.
  for (let i = 0; i < 7000; i++) {
    const x = variation(i, 18) * size,
      y = variation(i, 29) * size
    const a = variation(i, 4) * 5
    const tone = 117 + variation(i, 13) * 137
    for (let j = 0; j < 7; j++) {
      const col = Math.floor(x + j * Math.cos(a) + size) % size
      const row = Math.floor(y + j * Math.sin(a) + size) % size
      const index = 4 * (row * size + col)
      bytes[index] = bytes[index + 1] = bytes[index + 2] = tone
    }
  }
  const texture = new DataTexture(bytes, size, size)
  texture.wrapS = texture.wrapT = RepeatWrapping
  texture.magFilter = LinearFilter
  texture.minFilter = LinearMipmapLinearFilter
  texture.generateMipmaps = true
  texture.anisotropy = 8
  texture.needsUpdate = true
  return texture
}

// Keep sampling the same height, color and track fields past the last hex.
// Increase spacing gradually through the verge, then stretch to the horizon.
const verge = 8
function axis(half: number) {
  const inner = Math.min(172, Math.ceil(half * 7))
  const step = half / inner
  const margin = Math.ceil(verge / (1.5 * step))
  const segments = 2 * (inner + margin + 40)
  function offset(index: number) {
    const n = index - segments / 2
    const extra = Math.abs(n) - inner
    if (extra <= 0) return n * step
    const near = Math.min(extra, margin)
    const far = extra - near
    const distance = step * near * (1 + (0.5 * near) / margin) + 2 * step * far + 0.078 * far * far
    return Math.sign(n) * (half + distance)
  }
  return { segments, offset }
}

function meadow(terrain: Terrain) {
  const { style, height, cx, cz } = terrain
  const col = axis(terrain.halfWidth)
  const row = axis(terrain.halfDepth)
  const geometry = new PlaneGeometry(1, 1, col.segments, row.segments)
  const { position, uv } = geometry.attributes
  const colors = new BufferAttribute(new Float32Array(position.count * 3), 3)
  const [shade, grass, dry] = style.grass.map(tint => new Color(tint))
  const dirt = new Color(style.track)
  const rock = new Color(style.stone[0])
  const color = new Color()
  for (let i = 0; i < position.count; i++) {
    const x = cx + col.offset(i % (col.segments + 1))
    const z = cz + row.offset(Math.floor(i / (col.segments + 1)))
    const y = height(x, z)
    position.setXYZ(i, x, y, z)
    uv.setXY(i, x / 2.72, z / 2.72)
    const mix = Math.min(1, Math.max(0, (terrain.grass(x, z) - 0.5) * 1.54 + 0.5))
    if (mix < 0.5) color.copy(shade).lerp(grass, mix * 2)
    else color.copy(grass).lerp(dry, mix * 2 - 1)
    color.lerp(dirt, terrain.track(x, z)).lerp(rock, Math.min(1, Math.max(0, (y - 4) / 7)))
    color.multiplyScalar(0.81 + 0.31 * variation(x, z))
    colors.setXYZ(i, color.r, color.g, color.b)
  }
  geometry.setAttribute('color', colors)
  geometry.computeVertexNormals()
  const texture = grain()
  const material = new MeshLambertMaterial({ vertexColors: true, map: texture })
  const field = new Mesh(geometry, material)
  field.receiveShadow = true
  return field
}

function plants(scene: Scene, terrain: Terrain, pieces: Miniatures) {
  const saplings = scatter(scene, fir(false), true, () => canopy(true, false))
  const pines = scatter(scene, fir(true), true, () => canopy(true, true))
  const oaks = scatter(scene, crown(false), true, () => canopy(false, false))
  const grove = scatter(scene, crown(true), true, () => canopy(false, true))
  const grass = scatter(scene, tuft(), false)
  const layers = [saplings, pines, oaks, grove, grass]
  const nearTrees = { pine: saplings, oak: oaks }
  const farTrees = { pine: pines, oak: grove }

  function tree(x: number, z: number, scale: number, distant = false) {
    const pine = variation(x, z) < 0.63
    const palette = pine ? terrain.style.pine : terrain.style.oak
    const tint = palette[Math.floor(variation(z + 1, x) * palette.length)]
    const trees = distant ? farTrees : nearTrees
    const foliage = pine ? trees.pine : trees.oak
    const yaw = variation(z, x) * 6
    foliage.plant(x, terrain.height(x, z), z, scale, tint, yaw)
    pieces.at(x, z, yaw)
    pieces.put('hex', '#543a28', [0, 0.25 * scale, 0], [0.048 * scale, 0.79 * scale, 0.057 * scale])
    // Continue the taper into the crown to connect the upper tiers.
    pieces.put('cone', '#63452e', [0, 0.85 * scale, 0], [0.043 * scale, 0.82 * scale, 0.041 * scale])
    if (!pine && !distant) {
      for (const s of [-1, 1]) {
        pieces.put(
          'hex',
          '#65472f',
          [s * 0.1 * scale, 0.42 * scale, 0],
          [0.026 * scale, 0.4 * scale, 0.032 * scale],
          0,
          -s * 0.63,
        )
      }
    }
  }

  function meadowPatch(x: number, z: number, count: number) {
    for (let i = 0; i < count; i++) {
      const u = x + variation(x + i, z) * 1.65 - 0.825
      const w = z + variation(z + i, x) * 1.5 - 0.75
      const v = variation(u, w)
      const track = terrain.track(u, w)
      if (track > 0.31) {
        if (v > 0.92) {
          pieces.at(u, w, v * 5)
          pieces.put('stone', terrain.style.stone[i % 3], [0, 0.009, 0], [0.061, 0.029, 0.041], 0.14)
        }
        continue
      }
      // Outward-facing blades leave a shorter patch around the figure's feet.
      const edge = Math.min(1, Math.hypot(u - x, w - z) * 1.55)
      const size = (0.32 + 0.59 * v) * (0.48 + 0.6 * edge) * (1 - track)
      const tint = terrain.style.grass[terrain.grass(u, w) > 0.64 ? 2 : 1]
      grass.plant(u, terrain.height(u, w), w, size, tint, 7 * v)
      if (v < 0.952 || edge < 0.69) continue
      pieces.at(u, w, v * 7)
      pieces.put('hex', '#4b642d', [0, 0.098, 0], [0.008, 0.22, 0.008])
      pieces.put('gem', v > 0.987 ? '#ef8045' : '#ffe59d', [0, 0.21, 0], [0.035, 0.026, 0.037])
    }
  }
  function detail(close: boolean, quality: UnitDetail = 'high') {
    for (const layer of layers) layer.detail(quality === 'high')
    grass.visible(close && quality === 'high')
  }
  return {
    tree,
    meadowPatch,
    detail,
    commit: () => layers.forEach(layer => layer.commit()),
    dispose: () => layers.forEach(layer => layer.dispose()),
  }
}

function woodland(p: ReturnType<typeof plants>, terrain: Terrain) {
  const { style, cx, cz, halfWidth, halfDepth, edge, grass } = terrain
  const count = Math.round((halfWidth + halfDepth + 28) * 8 * 28 * style.treeDensity)
  for (let i = 0; i < count; i++) {
    const x = cx + (variation(i, 71) * 2 - 1) * (halfWidth + 28)
    const z = cz + (variation(i, 51) * 2 - 1) * (halfDepth + 28)
    const d = edge(x, z)
    if (d < 1.8 || grass(x * 0.35, z * 0.35) > 0.61 || terrain.track(x, z) > 0.2) continue
    p.tree(x, z, Math.min(0.54 + d * 0.282, 0.99 + variation(i, 55) * 2.37), d > 6)
  }
}

function rocks(m: Miniatures, terrain: Terrain, symbol: string, v: number) {
  for (let i = 0; i < 10; i++) {
    const r = symbol === '#' ? 0.46 / (1 + i * 0.53) : 0.13
    const d = !i && symbol === '#' ? 0 : 0.38 + 0.26 * variation(v, i)
    const h = r * (1.01 + 0.79 * variation(i, v))
    const x = d * Math.cos(i * 2.4),
      z = d * Math.sin(i * 2.4)
    m.put('stone', terrain.style.stone[i % 3], [x, h * 0.34, z], [r * 1.23, h, r], 0.28, v * 0.63 - 0.34, i)
    if (i < 3 && symbol === '#') {
      m.put('stone', '#797d50', [x - 0.053, h * 0.96, z], [r * 0.82, h * 0.32, r * 0.88], 0.17, v * 0.52 - 0.19, i)
    }
  }
}

// Continue the staggered meadow patches on all sides, including corners.
// These sample points have no gameplay meaning. Fade density into the woods.
function roadside(p: ReturnType<typeof plants>, map: BattleMap, terrain: Terrain, density: number) {
  const margin = Math.ceil(verge / 1.5)
  const count = 2 * margin * (map.width + map.height + 2 * margin)
  const limit = Math.min(density, Math.ceil(11000 / count))
  for (let y = -margin; y < map.height + margin; y++) {
    for (let col = -margin; col < map.width + margin; col++) {
      if (y >= 0 && col >= 0 && y < map.height && col < map.width) continue
      const { x, z } = point({ x: col, y })
      const distance = terrain.edge(x, z)
      const t = Math.min(1, Math.max(0, (distance - 1.5) / (verge - 1.5)))
      const coverage = 1 - t * t * (3 - 2 * t)
      if (coverage > 0) p.meadowPatch(x, z, Math.round(limit * coverage))
    }
  }
}

export function landscape(scene: Scene, map: BattleMap, terrain: Terrain) {
  const field = meadow(terrain)
  scene.add(field)
  const m = new Miniatures(scene, terrain.height)
  const cover = plants(scene, terrain, m)
  woodland(cover, terrain)
  // Bound the blade count on large custom maps.
  const density = Math.min(terrain.style.grassDensity, Math.ceil(18000 / (map.width * map.height)))
  map.rows.forEach((row, y) =>
    [...row].forEach((symbol, col) => {
      const { x, z } = point({ x: col, y })
      const v = variation(x, z)
      cover.meadowPatch(x, z, density)
      if (symbol === 'f') {
        cover.tree(x - 0.52, z - 0.26, 1.55 + 0.32 * v)
        cover.tree(x + 0.54, z - 0.34, 1.11)
        cover.tree(x + 0.48, z + 0.48, 0.76)
      } else if (symbol === '#' || symbol === 'g') {
        m.at(x, z)
        rocks(m, terrain, symbol, v)
      }
    }),
  )
  roadside(cover, map, terrain, density)
  cover.commit()
  m.commit()
  return {
    surface: field.geometry,
    detail: cover.detail,
    noise: field.material.map!,
    dispose() {
      cover.dispose()
      m.dispose()
      scene.remove(field)
      field.geometry.dispose()
      field.material.map!.dispose()
      field.material.dispose()
    },
  }
}
