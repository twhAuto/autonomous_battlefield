import {
  BufferAttribute, Color, DataTexture, LinearFilter, LinearMipmapLinearFilter,
  Mesh, MeshLambertMaterial, PlaneGeometry, RepeatWrapping, type Scene,
} from 'three'
import type { BattleMap } from '../api/battles'
import { point } from './frame'
import { Miniatures } from './miniatures'
import { type Terrain, variation } from './terrain'

// A repeatable grain texture supplies fine ground detail and the noise source
// for the cloud layer. Generating it locally keeps replay self-contained.
function grain() {
  const size = 128
  const bytes = new Uint8Array(size * size * 4)
  for (let i = 0; i < size * size; i++) {
    const v = 112 + 143 * variation(i, 9)
    bytes.set([v, v, v, 255], i * 4)
  }
  const texture = new DataTexture(bytes, size, size)
  texture.wrapS = texture.wrapT = RepeatWrapping
  texture.magFilter = LinearFilter
  texture.minFilter = LinearMipmapLinearFilter
  texture.generateMipmaps = true
  texture.needsUpdate = true
  return texture
}

// Spend most vertices on the meadow and stretch the outer rings out to the horizon.
function axis(half: number) {
  const inner = Math.min(100, Math.ceil(half * 3))
  const segments = 2 * (inner + 40)
  function offset(index: number) {
    const n = index - segments / 2
    const extra = Math.abs(n) - inner
    return extra <= 0 ? n * half / inner : Math.sign(n) * (half + extra * .38 + extra * extra * .085)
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
    uv.setXY(i, x / 4, z / 4)
    const mix = terrain.grass(x, z)
    if (mix < .5) color.copy(shade).lerp(grass, mix * 2)
    else color.copy(grass).lerp(dry, mix * 2 - 1)
    color.lerp(dirt, terrain.track(x, z)).lerp(rock, Math.min(1, Math.max(0, (y - 4) / 7)))
    color.multiplyScalar(.74 + .5 * variation(x, z))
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

function tree(m: Miniatures, terrain: Terrain, x: number, z: number, scale: number) {
  const { pine, oak } = terrain.style
  const v = variation(x, z)
  m.at(x, z, v * 6)
  m.put('hex', '#563d29', 0, .31 * scale, 0, .056 * scale, .85 * scale, .062 * scale)
  if (v < .68) {
    pine.forEach((color, i) => {
      const r = (.36 - .075 * i) * scale
      m.put('cone', color, 0, (.53 + i * .28) * scale, 0, r, (.83 - i * .07) * scale, r, .05, .045 * i, i)
    })
  } else {
    for (let i = 0; i < 5; i++) {
      const s = scale * (.26 + .11 * variation(x + i, z))
      m.put('gem', oak[Math.floor(variation(z + i, x) * oak.length)], Math.sin(5 * i) * s * .74,
        (.65 + i * .085) * scale, Math.cos(5 * i) * s * .74, s, s * 1.12, s, i, v)
    }
  }
}

function woodland(m: Miniatures, terrain: Terrain) {
  const { style, cx, cz, halfWidth, halfDepth, edge, grass } = terrain
  const count = Math.round((halfWidth + halfDepth + 28) * 8 * 28 * style.treeDensity)
  for (let i = 0; i < count; i++) {
    const x = cx + (variation(i, 71) * 2 - 1) * (halfWidth + 28)
    const z = cz + (variation(i, 51) * 2 - 1) * (halfDepth + 28)
    const d = edge(x, z)
    if (d < 2 || grass(x * .35, z * .35) > .59 || terrain.track(x, z) > .2) continue
    tree(m, terrain, x, z, Math.min(.64 + d * .27, 1.15 + variation(i, 55) * 2.8))
  }
}

function rocks(m: Miniatures, terrain: Terrain, symbol: string, v: number) {
  const large = symbol === '#'
  for (let i = 0; i < 7; i++) {
    const r = large ? .14 + variation(v, i) * .27 : .15
    const d = i === 0 && large ? 0 : .52
    const h = i === 0 && large ? 1 + v * .6 : r * (1 + variation(i, v))
    m.put('stone', terrain.style.stone[i % 3], d * Math.cos(i), h * .23, d * Math.sin(i), r, h, r, .19, v * .6 - .3, i)
  }
}

function wildflowers(m: Miniatures, terrain: Terrain, x: number, z: number) {
  for (let i = 0; i < terrain.style.grassDensity; i++) {
    const u = x + variation(x + i, z) * 1.6 - .8
    const w = z + variation(z + i, x) * 1.6 - .8
    if (terrain.track(u, w) > .3) continue
    const v = variation(u, w)
    const h = .055 + v * .17
    m.at(u, w, 7 * v)
    m.put('cone', '#66782b', 0, h * .4, 0, .035, h, .027, 0, -.28)
    m.put('cone', '#b5b73d', -.04, h * .3, 0, .026, h * .85, .026, 0, .38)
    if (v > .8) m.put('gem', v > .95 ? '#f37b3a' : '#ffefad', .026, h * .83, 0, .047, .037, .05)
  }
}

export function landscape(scene: Scene, map: BattleMap, terrain: Terrain) {
  const field = meadow(terrain)
  scene.add(field)
  const m = new Miniatures(scene, terrain.height)
  woodland(m, terrain)
  map.rows.forEach((row, y) => [...row].forEach((symbol, col) => {
    const { x, z } = point({ x: col, y })
    const v = variation(x, z)
    if (symbol === 'f') {
      tree(m, terrain, x - .52, z - .26, 1.12 + .32 * v)
      tree(m, terrain, x + .54, z - .34, .84)
      tree(m, terrain, x + .48, z + .48, .56)
    } else if (symbol === '#' || symbol === 'g') {
      m.at(x, z)
      rocks(m, terrain, symbol, v)
    } else {
      wildflowers(m, terrain, x, z)
    }
  }))
  m.commit()
  return {
    surface: field.geometry,
    noise: field.material.map!,
    dispose() {
      m.dispose()
      scene.remove(field)
      field.geometry.dispose()
      field.material.map!.dispose()
      field.material.dispose()
    },
  }
}
