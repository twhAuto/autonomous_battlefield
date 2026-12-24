// Procedural foliage for High detail. The texture is local to each curved
// bough, never a camera-facing picture of a tree.
import {
  BufferGeometry,
  DataTexture,
  DoubleSide,
  Float32BufferAttribute,
  LinearFilter,
  LinearMipmapLinearFilter,
  MeshLambertMaterial,
} from 'three'
import { variation } from './terrain'

const size = 192
type Point = [number, number, number]
const circle = 2 * Math.PI

function paintLeaf(pixels: Uint8Array, u: number, v: number, tone: number, wood: boolean) {
  if (u < 0 || u >= size || v < 0 || v >= size) return
  const offset = 4 * (v * size + u)
  pixels[offset] = tone
  pixels[offset + 1] = wood ? tone * 0.78 : tone
  pixels[offset + 2] = wood ? tone * 0.54 : tone
  pixels[offset + 3] = 255
}

function foliageBrush(pixels: Uint8Array) {
  // Tapered strokes form the twig, side shoots and their leaves.
  function stroke(x: number, y: number, dx: number, dy: number, width: number, light: number, wood = false) {
    const length = Math.hypot(dx, dy)
    const steps = Math.ceil(length * 1.6)
    for (let i = 0; i <= steps; i++) {
      const t = i / steps
      const radius = width * (wood ? 1 - 0.76 * t : Math.sin(Math.PI * t) ** 0.67)
      for (let n = -radius; n <= radius; n += 0.72) {
        const u = Math.round(x + t * dx + (n * dy) / length)
        const v = Math.round(y + t * dy - (n * dx) / length)
        const tone = Math.min(255, light * (0.82 + 0.18 * t) * (n < 0 ? 0.91 : 1.05))
        paintLeaf(pixels, u, v, tone, wood)
      }
    }
  }
  return stroke
}

function sideShoots(stroke: ReturnType<typeof foliageBrush>, pine: boolean) {
  const count = pine ? 21 : 12
  const leafLength = pine ? 13 : 19
  const leafWidth = pine ? 1.24 : 4.86
  const rows = pine ? 19 : 11
  for (let i = 0; i < rows; i++)
    for (const s of [-1, 1]) {
      const a = variation(i, s)
      const t = (i + 0.34 * a) / rows
      const y = 4 + t * 150
      const dx = s * (22 + 56 * Math.sin(Math.PI * (0.1 + 0.9 * t)) ** 0.6) * (0.69 + 0.28 * a)
      const dy = 28 + 13 * variation(s, i)
      stroke(96, y, dx, dy, 1.8, 126, true)
      const ux = dx / Math.hypot(dx, dy),
        uy = dy / Math.hypot(dx, dy)
      for (let j = 0; j < count; j++) {
        const v = variation(i * count + j, s + 13)
        const along = j / count
        const angle = (j % 2 ? 1 : -1) * (0.42 + v * 0.89)
        const len = leafLength * (0.66 + variation(j, i) * 0.57)
        stroke(
          96 + dx * along,
          y + dy * along,
          len * (ux * Math.cos(angle) + uy * Math.sin(angle)),
          len * (uy * Math.cos(angle) - ux * Math.sin(angle)),
          leafWidth,
          154 + 69 * v + 24 * t,
        )
      }
    }
}

function spray(pine: boolean) {
  const pixels = new Uint8Array(size * size * 4)
  // Transparent texels retain neutral color for mip filtering at the tree line.
  pixels.fill(255)
  for (let i = 3; i < pixels.length; i += 4) pixels[i] = 0

  const stroke = foliageBrush(pixels)
  stroke(96, 1, 0, 177, 4.5, 116, true)
  sideShoots(stroke, pine)
  const map = new DataTexture(pixels, size, size)
  map.magFilter = LinearFilter
  map.minFilter = LinearMipmapLinearFilter
  map.generateMipmaps = true
  map.needsUpdate = true
  return map
}

const crowns = {
  pine: { near: { tiers: 12, boughs: 14 }, far: { tiers: 7, boughs: 8 }, twist: 1.5 },
  oak: { near: { tiers: 7, boughs: 16 }, far: { tiers: 4, boughs: 10 }, twist: 2.46 },
}

function branches(pine: boolean, distant: boolean) {
  const positions: number[] = [],
    colors: number[] = [],
    uv: number[] = [],
    indices: number[] = []
  // Each branch slopes away from its stem, twists and droops at the tip.
  function bough(root: Point, angle: number, length: number, width: number, rise: number, twist: number, tint: number) {
    const count = distant ? 1 : 3
    const start = positions.length / 3
    const cos = Math.cos(angle),
      sin = Math.sin(angle)
    for (let i = 0; i <= count; i++) {
      const t = i / count
      const r = length * t
      const y = root[1] + rise * t + 0.19 * length * Math.sin(t * Math.PI)
      for (const side of [-1, 1]) {
        const spread = side * width * (0.74 + 0.26 * t)
        const span = spread * Math.cos(twist)
        positions.push(root[0] + cos * r - sin * span, y + spread * Math.sin(twist), root[2] + sin * r + cos * span)
        const shade = tint * (0.58 + 0.71 * t)
        colors.push(shade, shade, shade)
        uv.push(side < 0 ? 0 : 1, t)
      }
      if (i) {
        const a = start + 2 * i
        indices.push(a - 2, a - 1, a, a, a - 1, a + 1)
      }
    }
  }

  const crown = pine ? crowns.pine : crowns.oak
  const { tiers, boughs } = distant ? crown.far : crown.near
  for (let i = 0; i < tiers; i++) {
    const t = i / tiers
    for (let j = 0; j < boughs; j++) {
      const v = variation(i, j)
      const a = ((j + 0.46 * v) * circle) / boughs + i * 2.4
      const twist = (variation(j + 31, i) - 0.5) * crown.twist
      const tint = 0.92 + 0.5 * t + 0.38 * variation(i + 10, j)
      if (pine) {
        const span = (0.395 - 0.339 * t) * (0.735 + 0.36 * v)
        const y = 0.42 + 0.877 * t + 0.062 * v
        bough([0, y, 0], a, span, 0.46 * span, -0.231 + 0.18 * t + 0.075 * v, twist, tint)
      } else {
        const spread = Math.sin((0.21 + 0.74 * t) * Math.PI)
        const r = spread * (0.3 + 0.15 * v)
        const origin: Point = [0.066 * Math.cos(i * 2.4), 0.54 + 0.51 * t + 0.105 * v, 0.057 * Math.sin(i * 2.4)]
        bough(origin, a, r, 0.18 + 0.074 * v, -0.153 + 0.34 * t + 0.103 * v, twist, tint)
      }
    }
  }
  // A tuft of upright shoots closes the tip above the highest radial tier.
  if (pine) {
    for (let i = 0; i < 7; i++) {
      bough(
        [0, 1.081, 0],
        i * 2.4,
        0.032 + 0.092 * variation(i, 24),
        0.052,
        0.246 - 0.093 * variation(i, 11),
        i * 0.7,
        1.54,
      )
    }
  }
  const tree = new BufferGeometry()
  tree.setAttribute('position', new Float32BufferAttribute(positions, 3))
  tree.setAttribute('color', new Float32BufferAttribute(colors, 3))
  tree.setAttribute('uv', new Float32BufferAttribute(uv, 2))
  tree.setIndex(indices)
  tree.computeVertexNormals()
  return tree
}

export function canopy(pine: boolean, distant: boolean) {
  const geometry = branches(pine, distant)
  const material = new MeshLambertMaterial({
    map: spray(pine),
    alphaTest: 0.32,
    side: DoubleSide,
    vertexColors: true,
    emissive: pine ? '#102014' : '#20290e',
  })
  return { geometry, material }
}
