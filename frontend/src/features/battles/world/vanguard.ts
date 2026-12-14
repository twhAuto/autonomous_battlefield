import {
  AnimationMixer, LoopOnce, Mesh, MeshStandardMaterial, SkinnedMesh, Texture, Vector3,
  type AnimationAction, type Object3D, type PerspectiveCamera, type Scene,
} from 'three'
import { GLTFLoader, type GLTF } from 'three/addons/loaders/GLTFLoader.js'
import { clone } from 'three/addons/utils/SkeletonUtils.js'
import { vanguardSettings, type UnitDetail } from './settings'

const clips = ['Idle', 'Walk', 'Run', 'Combat', 'Death'] as const
export type Motion = typeof clips[number]
export type ModelStatus = 'loading' | 'ready' | 'unavailable'

// Decode embedded images directly. The frontend's content policy disallows
// fetching temporary blob URLs, which is the loader's default for embedded PNGs.
export async function parseVanguard(bytes: ArrayBuffer) {
  const loader = new GLTFLoader().register(parser => ({
    name: 'EmbeddedReplayTexture',
    async loadTexture(index) {
      const image = parser.json.images[parser.json.textures[index].source]
      const data = await parser.getDependency('bufferView', image.bufferView)
      const bitmap = await createImageBitmap(new Blob([data], { type: image.mimeType }), { colorSpaceConversion: 'none' })
      const texture = new Texture(bitmap)
      texture.flipY = false
      texture.needsUpdate = true
      return texture
    },
  }))
  const model = await loader.parseAsync(bytes, '')
  let hasCloth = false
  model.scene.traverse(node => {
    if (node instanceof SkinnedMesh && node.material.name === 'Faction') hasCloth = true
  })
  if (!hasCloth || clips.some(name => !model.animations.some(a => a.name === name && a.duration > 0))) {
    disposeModel(model)
    throw new Error('Incompatible Vanguard model')
  }
  return model
}

function releaseSkeleton(root: Object3D) {
  root.traverse(node => {
    if (node instanceof SkinnedMesh) node.skeleton.dispose()
  })
}

function disposeModel(model: GLTF) {
  const maps = new Set<Texture>()
  model.scene.traverse(node => {
    if (!(node instanceof Mesh)) return
    node.geometry.dispose()
    for (const material of [node.material].flat()) {
      for (const value of Object.values(material)) if (value instanceof Texture) maps.add(value)
      material.dispose()
    }
  })
  for (const map of maps) {
    map.dispose()
    map.image?.close?.()
  }
  releaseSkeleton(model.scene)
}

// Only the skeleton, animation state and dyed cloth vary per character.
function character(model: GLTF) {
  const root = clone(model.scene)
  root.scale.setScalar(vanguardSettings.scale)
  const cloth: MeshStandardMaterial[] = []
  root.traverse(node => {
    if (!(node instanceof SkinnedMesh)) return
    node.castShadow = node.receiveShadow = true
    if (node.material.name === 'Faction') {
      node.material = node.material.clone()
      cloth.push(node.material)
    }
  })
  const mixer = new AnimationMixer(root)
  const actions = new Map(model.animations.map(clip => [clip.name, mixer.clipAction(clip)]))
  let current: AnimationAction | undefined
  return {
    root,
    sample(motion: Motion, phase: number, color: string) {
      for (const panel of cloth) panel.color.set(color)
      const action = actions.get(motion)!
      if (current !== action) {
        current?.stop()
        current = action.reset().setLoop(LoopOnce, 1).play()
      }
      // Seek the clip directly. A redraw, seek or changed playback speed must
      // never accumulate animation time from a different frame or character.
      current.time = phase * current.getClip().duration
      mixer.update(0)
    },
    dispose() {
      root.removeFromParent()
      mixer.stopAllAction()
      mixer.uncacheRoot(root)
      releaseSkeleton(root)
      for (const panel of cloth) panel.dispose()
    },
  }
}

export function vanguardLayer(scene: Scene, redraw: () => void, status: (value: ModelStatus) => void) {
  const pool: ReturnType<typeof character>[] = []
  const abort = new AbortController()
  const point = new Vector3()
  let model: GLTF | undefined
  let requested = false
  let used = 0
  let detail: UnitDetail = 'auto'
  let camera: PerspectiveCamera
  let scale = 0

  async function load() {
    requested = true
    status('loading')
    try {
      const response = await fetch(vanguardSettings.url, { signal: abort.signal })
      if (!response.ok) throw new Error('Vanguard asset unavailable')
      const asset = await parseVanguard(await response.arrayBuffer())
      if (abort.signal.aborted) {
        disposeModel(asset)
        return
      }
      model = asset
      status('ready')
      redraw()
    } catch {
      if (!abort.signal.aborted) status('unavailable')
    }
  }

  return {
    begin(view: PerspectiveCamera, height: number, quality: UnitDetail) {
      camera = view
      scale = height * view.projectionMatrix.elements[5] / 2
      detail = quality
      used = 0
      for (const actor of pool) actor.root.visible = false
    },
    place(x: number, y: number, z: number, yaw: number, color: string, motion: Motion, phase: number) {
      if (detail === 'low') return false
      point.set(x, y + .8, z).applyMatrix4(camera.matrixWorldInverse)
      const depth = -point.z
      if (detail === 'auto' && scale / depth < vanguardSettings.detailPixels) return false
      if (!requested) void load()
      if (!model) return false
      // Cull offscreen figures before evaluating their skin and casting shadows.
      if (depth < -1 || Math.abs(point.x) > depth / camera.projectionMatrix.elements[0] + 2 ||
        Math.abs(point.y) > depth / camera.projectionMatrix.elements[5] + 2) return true
      if (!pool[used]) {
        const actor = character(model)
        scene.add(actor.root)
        pool.push(actor)
      }
      const actor = pool[used++]
      actor.root.visible = true
      actor.root.position.set(x, y, z)
      actor.root.rotation.y = yaw
      actor.sample(motion, phase, color)
      return true
    },
    dispose() {
      abort.abort()
      for (const actor of pool) actor.dispose()
      if (model) disposeModel(model)
    },
  }
}

export type VanguardLayer = ReturnType<typeof vanguardLayer>
