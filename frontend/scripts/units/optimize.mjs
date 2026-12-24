// Keep the detailed model at every zoom. Reduce tessellation at export time,
// independently per material, keeping the surviving vertices' original skin,
// texture coordinates and authored normals. No simplifier ships to the browser.
import { MeshoptSimplifier } from 'meshoptimizer'
import { BufferAttribute } from 'three'

await MeshoptSimplifier.ready

function compact(attribute, remap, count) {
  const width = attribute.itemSize
  const values = new attribute.array.constructor(count * width)
  for (let i = 0; i < remap.length; i++) {
    const destination = remap[i]
    if (destination >= count) continue
    for (let j = 0; j < width; j++) values[destination * width + j] = attribute.array[i * width + j]
  }
  const packed = new BufferAttribute(values, width, attribute.normalized)
  packed.name = attribute.name
  return packed
}

export function optimize(geometry, accents) {
  const indices = []
  const positions = geometry.getAttribute('position').array
  for (const group of geometry.groups) {
    const input = Uint32Array.from(geometry.index.array.subarray(group.start, group.start + group.count))
    const target = Math.floor(input.length / 12) * 3
    const [output] = MeshoptSimplifier.simplify(input, positions, 3, target, 0.01, ['ErrorAbsolute', 'LockBorder'])
    group.start = indices.length
    for (const index of output) indices.push(index)
    if (group.materialIndex === 0) for (const index of accents) indices.push(index)
    group.count = indices.length - group.start
  }
  const triangles = Uint32Array.from(indices)
  const [remap, count] = MeshoptSimplifier.compactMesh(triangles)
  const index = count > 65535 ? triangles : Uint16Array.from(triangles)
  geometry.setIndex(new BufferAttribute(index, 1))
  for (const [name, attribute] of Object.entries(geometry.attributes)) {
    geometry.setAttribute(name, compact(attribute, remap, count))
  }
}
