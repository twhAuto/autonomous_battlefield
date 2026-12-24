// A handful of authored meshes, repeated with deterministic transforms. Heights
// are measured from the local ground so these shapes can be swapped independently.
import {
  BufferGeometry,
  Color,
  DoubleSide,
  Float32BufferAttribute,
  IcosahedronGeometry,
  InstancedMesh,
  MeshLambertMaterial,
  Object3D,
  type Scene,
} from 'three'
import type { canopy } from './canopy'
import { variation } from './terrain'

type XYZ = [number, number, number]
const circle = Math.PI * 2

function geometry() {
  const positions: number[] = [],
    colors: number[] = []
  function triangle(a: XYZ, b: XYZ, c: XYZ, shade: number, tip = shade) {
    positions.push(...a, ...b, ...c)
    colors.push(shade, shade, shade, shade, shade, shade, tip, tip, tip)
  }
  function finish() {
    const mesh = new BufferGeometry()
    mesh.setAttribute('position', new Float32BufferAttribute(positions, 3))
    mesh.setAttribute('color', new Float32BufferAttribute(colors, 3))
    mesh.computeVertexNormals()
    return mesh
  }
  return { triangle, finish }
}

function ring(angle: number, radius: number, height: number): XYZ {
  return [Math.cos(angle) * radius, height, Math.sin(angle) * radius]
}

// Broad lower boughs alternate with short drooping sprays. Distant instances
// have fewer tiers and smaller silhouettes at the tree line.
export function fir(distant: boolean) {
  const mesh = geometry()
  const levels = distant ? 5 : 8
  const count = distant ? 7 : 12
  for (let i = 0; i < levels; i++) {
    const t = i / levels
    const width = 0.306 * (1 - t * 0.825)
    const y = 0.185 + t * 0.87
    const edge = (j: number) => {
      const a = (j / count) * circle + i * 2.4
      const v = variation(j % count, i)
      return ring(a, width * (0.69 + 0.42 * v), y + v * 0.064 + (j % 2) * 0.026)
    }
    for (let j = 0; j < count; j++) {
      const left = edge(j),
        right = edge(j + 1)
      const hue = 0.48 + 0.35 * t + 0.25 * variation(i, j)
      const top: XYZ = [0.022 * t, y + 0.382 - 0.097 * t, 0.019 * t]
      // Wind the upper surface toward the light.
      mesh.triangle(right, left, top, hue, hue * 1.48)
      if (distant) continue
      const mid: XYZ = [(left[0] + right[0]) * 0.62, Math.min(left[1], right[1]) - 0.046, (left[2] + right[2]) * 0.62]
      const stem: XYZ = [0, y + 0.13, 0]
      mesh.triangle(left, mid, stem, hue * 0.84, hue)
      mesh.triangle(mid, right, stem, hue * 1.12, hue)
    }
  }
  return mesh.finish()
}

// The irregular lobes overlap but have independent normals to catch sunlight.
export function crown(distant: boolean) {
  const mesh = geometry()
  const ico = new IcosahedronGeometry(1)
  const pos = ico.getAttribute('position')
  function vertex(k: number, offset: XYZ, radius: number): XYZ {
    return [offset[0] + radius * pos.getX(k), offset[1] + radius * pos.getY(k) * 1.19, offset[2] + radius * pos.getZ(k)]
  }
  const clusters = distant ? 7 : 12
  for (let i = 0; i < clusters; i++) {
    const t = i / (clusters - 1)
    const offset = ring(i * 2.4, 0.246 * (1 - t * t), 0.535 + 0.431 * t)
    const radius = (distant ? 0.231 : 0.209) * (0.82 + 0.35 * variation(i, 11))
    for (let j = 0; j < pos.count; j += 3) {
      const a = vertex(j, offset, radius)
      const b = vertex(j + 1, offset, radius)
      const c = vertex(j + 2, offset, radius)
      const tint = 0.33 + 0.59 * a[1] + 0.18 * variation(i, j)
      mesh.triangle(a, b, c, tint, tint * 1.12)
      if (!distant && j % 2 === 0) {
        mesh.triangle(a, b, [a[0] * 1.15, a[1] + 0.099, a[2] * 1.13], tint, tint * 1.52)
      }
    }
  }
  ico.dispose()
  return mesh.finish()
}

export function tuft() {
  const mesh = geometry()
  for (let i = 0; i < 11; i++) {
    const a = i * 2.4
    const radius = 0.024 + 0.123 * variation(i, 5)
    const height = 0.075 + 0.158 * variation(i, 14)
    const root = ring(a, radius, -0.028)
    const tip = ring(a, radius + height * 0.41, height)
    const dx = 0.015 * Math.sin(a),
      dz = 0.015 * Math.cos(a)
    const left: XYZ = [root[0] + dx, root[1], root[2] - dz]
    const right: XYZ = [root[0] - dx, root[1], root[2] + dz]
    const shade = 0.58 + 0.29 * variation(i, 13)
    mesh.triangle(left, right, tip, shade, 1.42)
  }
  return mesh.finish()
}

export function scatter(
  scene: Scene,
  shape: BufferGeometry,
  castShadow: boolean,
  high?: () => ReturnType<typeof canopy>,
) {
  const material = new MeshLambertMaterial({ side: DoubleSide, vertexColors: true })
  if (!castShadow) material.emissive.set('#363912')
  const brush = new Object3D()
  const color = new Color()
  const matrices: number[] = []
  const colors: number[] = []
  let detailed: ReturnType<typeof canopy> | undefined
  let batch: InstancedMesh | undefined
  return {
    plant(x: number, y: number, z: number, size: number, tint: string, yaw: number) {
      brush.position.set(x, y, z)
      brush.rotation.y = yaw
      brush.scale.set(size, size * (0.86 + 0.28 * variation(z, x)), size)
      brush.updateMatrix()
      matrices.push(...brush.matrix.elements)
      color
        .set(tint)
        .multiplyScalar(0.79 + 0.33 * variation(x, z))
        .toArray(colors, colors.length)
    },
    detail(enabled: boolean) {
      if (!high || !batch) return
      if (enabled) detailed ??= high()
      const geometry = enabled && detailed ? detailed.geometry : shape
      if (geometry === batch.geometry) return
      batch.geometry = geometry
      batch.material = enabled && detailed ? detailed.material : material
      batch.boundingSphere = null
    },
    visible(show: boolean) {
      if (batch) batch.visible = show
    },
    commit() {
      if (!matrices.length) return
      batch = new InstancedMesh(shape, material, matrices.length / 16)
      batch.instanceMatrix.array.set(matrices)
      batch.setColorAt(0, color)
      batch.instanceColor!.array.set(colors)
      batch.castShadow = castShadow
      batch.receiveShadow = true
      scene.add(batch)
      matrices.length = colors.length = 0
    },
    dispose() {
      batch?.removeFromParent()
      batch?.dispose()
      detailed?.geometry.dispose()
      detailed?.material.map?.dispose()
      detailed?.material.dispose()
      shape.dispose()
      material.dispose()
    },
  }
}
