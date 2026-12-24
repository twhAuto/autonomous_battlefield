// Original replay character in metres. Rest pose faces +Z, with the soles on Y=0.
import {
  Bone,
  BufferGeometry,
  Color,
  Float32BufferAttribute,
  Group,
  MeshStandardMaterial,
  Mesh,
  Skeleton,
  SkinnedMesh,
  Uint16BufferAttribute,
  Vector3,
} from 'three'

import { optimize } from './optimize.mjs'

export const steel = '#a3b5c7',
  rim = '#d6e2e5',
  iron = '#50617a',
  dark = '#1b2333'
export const gold = '#f0b95e',
  leather = '#633f2c',
  mail = '#8493a1',
  cloth = '#ffffff'
export const sides = [-1, 1]

export function rig() {
  const joints = []
  const points = new Map()
  function joint(name, parent, x, y, z = 0) {
    const bone = new Bone()
    bone.name = name
    points.set(bone, new Vector3(x, y, z))
    bone.position.copy(points.get(bone))
    if (parent) {
      bone.position.sub(points.get(parent))
      parent.add(bone)
    }
    joints.push(bone)
    return bone
  }
  const positions = [],
    colors = [],
    uv = [],
    bones = [],
    weights = []
  const armor = [],
    livery = [],
    flutter = [],
    accents = []
  // The four atlas strips hold brushed steel, mail, fabric and hide respectively.
  function surface(bone, tint, columns, rows, sample) {
    const team = tint === cloth
    const indices = team ? livery : armor
    const strip = team ? 2 : tint === mail ? 1 : tint === leather ? 3 : 0
    const color = new Color(tint)
    const first = positions.length / 3
    for (let j = 0; j <= rows; j++) {
      for (let i = 0; i <= columns; i++) {
        const u = i / columns,
          v = j / rows
        const [x, y, z, shade = 1, parentWeight = 0, wind] = sample(u, v, j)
        if (wind) flutter.push([positions.length, wind])
        positions.push(x, y, z)
        colors.push(color.r * shade, color.g * shade, color.b * shade)
        uv.push(u, (strip + 0.02 + 0.96 * v) / 4)
        if (bone) {
          bones.push(joints.indexOf(bone), parentWeight ? joints.indexOf(bone.parent) : 0, 0, 0)
          weights.push(1 - parentWeight, parentWeight, 0, 0)
        }
        if (!i || !j) continue
        const a = first + (j - 1) * (columns + 1) + i - 1
        const b = a + columns + 1
        indices.push(a, a + 1, b, b, a + 1, b + 1)
      }
    }
  }

  // Loft a sequence of cross sections, from hem to crown. Optional offsets
  // shape the silhouette and allow overlapping articulated plates.
  function loft(bone, tint, x, sections, segments = 14, sculpt) {
    surface(bone, tint, segments, sections.length - 1, (u, v, row) => {
      const [y, w, d, z = 0, shift = 0, mix = 0] = sections[row]
      const a = (u - 0.5) * 2 * Math.PI
      const p = [x + shift + w * Math.sin(a), y, z + d * Math.cos(a), 0.78 + 0.22 * v, mix]
      sculpt?.(p, a, v)
      return p
    })
  }

  function round(bone, tint, x, y, z, w, h, d, n = 8) {
    // Small isolated features such as eyes and rivets can disappear under
    // global simplification. Author them economically and keep their faces.
    const accent = bone && tint !== cloth && Math.max(w, h, d) <= 0.04
    const start = armor.length
    const rows = accent ? 3 : 5
    const sections = []
    for (let i = 0; i <= rows; i++) {
      const angle = Math.PI * (i / rows - 0.5)
      sections.push([y + h * Math.sin(angle), w * Math.cos(angle), d * Math.cos(angle), z])
    }
    loft(bone, tint, x, sections, accent ? 6 : n)
    if (accent) accents.push(...armor.splice(start))
  }

  function band(bone, tint, x, y, z, w, h, d) {
    // Keep narrow trim outside the underlying plates, even when its bevels
    // are smaller than the surface simplification tolerance.
    if (bone && h < 0.11) {
      loft(
        bone,
        tint,
        x,
        [
          [y - h / 2, w + 0.002, d + 0.002, z],
          [y + h / 2, w + 0.002, d + 0.002, z],
        ],
        14,
      )
      return
    }
    loft(
      bone,
      tint,
      x,
      [
        [y - h / 2, w * 0.93, d * 0.93, z],
        [y - h * 0.32, w, d, z],
        [y + h * 0.32, w, d, z],
        [y + h / 2, w * 0.93, d * 0.93, z],
      ],
      16,
    )
  }

  function finish(name) {
    const geometry = new BufferGeometry()
    geometry.setAttribute('position', new Float32BufferAttribute(positions, 3))
    geometry.setAttribute('color', new Float32BufferAttribute(colors, 3))
    geometry.setAttribute('uv', new Float32BufferAttribute(uv, 2))
    if (joints.length) {
      geometry.setAttribute('skinIndex', new Uint16BufferAttribute(bones, 4))
      geometry.setAttribute('skinWeight', new Float32BufferAttribute(weights, 4))
    }
    geometry.setIndex([...armor, ...livery, ...accents])
    geometry.addGroup(0, armor.length, 0)
    geometry.addGroup(armor.length, livery.length, 1)
    geometry.computeVertexNormals()
    const materials = [
      new MeshStandardMaterial({ name: 'Harness', roughness: 0.51, metalness: 0.32, vertexColors: true }),
      new MeshStandardMaterial({ name: 'Faction', roughness: 0.91, vertexColors: true }),
    ]
    if (flutter.length) {
      const offsets = new Float32Array(positions.length)
      for (const [index, delta] of flutter) offsets.set(delta, index)
      const target = new Float32BufferAttribute(offsets, 3)
      target.name = 'FlagFlutter'
      geometry.morphTargetsRelative = true
      geometry.morphAttributes.position = [target]
    }
    if (!joints.length) {
      const building = new Mesh(geometry, materials)
      building.name = name
      return building
    }
    optimize(geometry, accents)
    const mesh = new SkinnedMesh(geometry, materials)
    mesh.name = name
    const root = new Group()
    root.add(joints[0], mesh)
    root.updateMatrixWorld()
    mesh.bind(new Skeleton(joints))
    return root
  }

  // A tapered stroke between two points, including flat end caps. A square
  // section gives hewn beams and a round section gives poles, bands and trim.
  function stroke(bone, tint, start, end, radius, tip = radius, segments = 8) {
    const origin = new Vector3(...start)
    const axis = new Vector3(...end).sub(origin)
    const ref = Math.abs(axis.y) < 0.98 * axis.length() ? new Vector3(0, 1, 0) : new Vector3(1, 0, 0)
    const right = new Vector3().crossVectors(axis, ref).normalize()
    const up = new Vector3().crossVectors(right, axis).normalize()
    surface(bone, tint, segments, 3, (u, _v, row) => {
      const a = u * Math.PI * 2 + (segments === 4 ? Math.PI / 4 : 0)
      const r = [0, radius, tip, 0][row]
      const point = origin.clone().addScaledVector(axis, row < 2 ? 0 : 1)
      return point
        .addScaledVector(right, r * Math.cos(a))
        .addScaledVector(up, r * Math.sin(a))
        .toArray()
    })
  }

  function block(bone, tint, x, y, z, w, h, d) {
    surface(bone, tint, 4, 3, (u, _v, row) => {
      const a = u * Math.PI * 2 + Math.PI / 4
      const r = row === 1 || row === 2 ? 0.5 : 0
      return [x + Math.sign(Math.sin(a)) * w * r, y + (row < 2 ? -0.5 : 0.5) * h, z + Math.sign(Math.cos(a)) * d * r]
    })
  }

  return { stroke, block, joint, joints, points, surface, loft, round, band, finish }
}
