// Run with Node 22.15+ from any directory. Only the generated GLB ships.
import { writeFile } from 'node:fs/promises'
import { crc32, deflateSync } from 'node:zlib'
import { GLTFExporter } from 'three/addons/exporters/GLTFExporter.js'
import { vanguard } from './model.mjs'
import { animations } from './animation.mjs'

// The exporter uses the browser FileReader API to return its binary buffer.
globalThis.FileReader = class {
  async readAsDataURL(blob) {
    this.result = 'data:application/octet-stream;base64,' + Buffer.from(await blob.arrayBuffer()).toString('base64')
    this.onloadend()
  }
}

function uint(value, little = false) {
  const buffer = Buffer.alloc(4)
  if (little) buffer.writeUInt32LE(value)
  else buffer.writeUInt32BE(value)
  return buffer
}

function pngChunk(name, data) {
  const chunk = Buffer.concat([Buffer.from(name), data])
  return Buffer.concat([uint(data.length), chunk, uint(crc32(chunk))])
}

// Grayscale PNG atlas. Light and dark repeating links, brushed striations,
// interleaved yarns and hide grain multiply the authored vertex colours.
function atlas() {
  const size = 512
  const rows = Buffer.alloc((size + 1) * size)
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      const n = Math.sin(x * 17.11 + y * 51.23) * 45678
      const noise = n - Math.floor(n)
      const dx = ((x + 5 * Math.floor(y/6)) % 10 - 5) / 5
      const dy = (y % 6 - 3) / 3
      const ring = Math.abs(Math.hypot(dx, dy) - .78)
      const tones = [
        230 + 8*Math.sin(y*4 + x*.09) + 17*noise,
        ring < .26 ? 189 - dy*61 : 68 + noise*49,
        194 + 26*(x%2) + 13*(y%2) + noise*22,
        162 + 70*noise + 17*Math.sin(x*.16 + Math.cos(y*.13)),
      ]
      rows[y*(size+1) + 1+x] = tones[Math.floor(y/128)]
    }
  }
  return Buffer.concat([
    Buffer.from('89504e470d0a1a0a','hex'),
    pngChunk('IHDR',Buffer.concat([uint(size),uint(size),Buffer.from([8,0,0,0,0])])),
    pngChunk('IDAT',deflateSync(rows)), pngChunk('IEND',Buffer.alloc(0)),
  ])
}

function pad(buffer, fill = 0) {
  return Buffer.concat([buffer, Buffer.alloc((4 - buffer.length % 4) % 4, fill)])
}

const gltf = await new GLTFExporter().parseAsync(vanguard(), { animations })
const mesh = pad(Buffer.from(gltf.buffers[0].uri.split(',')[1], 'base64'))
const image = atlas()
gltf.images = [{ bufferView: gltf.bufferViews.length, mimeType: 'image/png' }]
gltf.bufferViews.push({ buffer: 0, byteOffset: mesh.length, byteLength: image.length })
gltf.textures = [{ source: 0 }]
for (const material of gltf.materials) {
  material.doubleSided = true
  material.pbrMetallicRoughness.baseColorTexture = { index: 0 }
}
const data = Buffer.concat([mesh, pad(image)])
gltf.buffers = [{ byteLength: data.length }]
const json = pad(Buffer.from(JSON.stringify(gltf)), 32)
const glb = Buffer.concat([
  Buffer.from('glTF'), uint(2,true), uint(28 + json.length + data.length,true),
  uint(json.length,true), Buffer.from('JSON'), json,
  uint(data.length,true), Buffer.from('BIN\0'), data,
])
await writeFile(new URL('../../src/features/battles/world/vanguard.glb', import.meta.url), glb)
console.log('Vanguard', glb.length, 'bytes,', gltf.skins[0].joints.length, 'joints,', gltf.animations.length, 'clips')
