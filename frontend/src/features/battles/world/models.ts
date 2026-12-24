import {
  AnimationMixer,
  LoopOnce,
  Mesh,
  type MeshStandardMaterial,
  Plane,
  Quaternion,
  SkinnedMesh,
  Texture,
  Vector3,
  type AnimationAction,
  type Object3D,
  type Skeleton,
  type PerspectiveCamera,
  type Scene,
} from 'three'
import { GLTFLoader, type GLTF } from 'three/addons/loaders/GLTFLoader.js'
import { clone } from 'three/addons/utils/SkeletonUtils.js'
import type { BuildingPose } from './construction'
import { buildingUrls, modelUrls, unitSettings, type UnitDetail } from './settings'

const clips = ['Idle', 'Walk', 'Run', 'Combat', 'Death'] as const
export type Motion = (typeof clips)[number]
export type ModelStatus = 'loading' | 'ready' | { failed: string[] }

// Decode embedded images directly. The frontend's content policy disallows
// fetching temporary blob URLs, which is the loader's default for embedded PNGs.
export async function parseModel(bytes: ArrayBuffer, building = false) {
  const loader = new GLTFLoader().register(parser => ({
    name: 'EmbeddedReplayTexture',
    async loadTexture(index) {
      const image = parser.json.images[parser.json.textures[index].source]
      const data = await parser.getDependency('bufferView', image.bufferView)
      const bitmap = await createImageBitmap(new Blob([data], { type: image.mimeType }), {
        colorSpaceConversion: 'none',
      })
      const texture = new Texture(bitmap)
      texture.flipY = false
      texture.needsUpdate = true
      return texture
    },
  }))
  const model = await loader.parseAsync(bytes, '')
  let hasCloth = false
  model.scene.traverse(node => {
    if (node instanceof Mesh && (building || node instanceof SkinnedMesh) && node.material.name === 'Faction')
      hasCloth = true
    if (node instanceof SkinnedMesh) {
      // Share the rest bounds rather than skinning every vertex for each
      // clone's first frame. Allow room for outstretched limbs and falls.
      if (!node.geometry.boundingSphere) node.geometry.computeBoundingSphere()
      node.boundingSphere = node.geometry.boundingSphere!.clone()
      node.boundingSphere.radius *= 2.5
    }
  })
  const missingClip = !building && clips.some(name => !model.animations.some(a => a.name === name && a.duration > 0))
  if (!hasCloth || missingClip) {
    disposeModel(model)
    throw new Error('Incompatible replay model')
  }
  return model
}

function releaseSkeleton(root: Object3D) {
  const skins = new Set<Skeleton>()
  root.traverse(node => {
    if (node instanceof SkinnedMesh) skins.add(node.skeleton)
  })
  for (const skin of skins) skin.dispose()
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

function poolAnimations(model: GLTF) {
  return new Map(model.animations.map(clip => [clip.name, clip]))
}

// Instances share geometry and textures. Each structure clips its own construction stage.
function instance(model: GLTF, type: string, building: boolean, animations: ReturnType<typeof poolAnimations>) {
  const root = building ? model.scene.clone() : clone(model.scene)
  if (!building) root.scale.setScalar(unitSettings.scaleByType.get(type) ?? unitSettings.scale)
  // glTF splits material groups into meshes. They can use one set of bone
  // matrices per actor when both the binding and joint order match.
  const bindings = new Map<Skeleton['boneInverses'], Skeleton>()
  const cloth: MeshStandardMaterial[] = []
  const masonry: MeshStandardMaterial[] = []
  const flags: Array<{ weights: number[]; index: number }> = []
  const ceiling = building ? new Plane(new Vector3(0, -1, 0), 100) : undefined
  root.traverse(node => {
    if (!(node instanceof Mesh)) return
    if (node instanceof SkinnedMesh) {
      const skin = node.skeleton
      const bound = bindings.get(skin.boneInverses)
      if (bound?.bones.length === skin.bones.length && bound.bones.every((bone, i) => bone === skin.bones[i])) {
        node.skeleton = bound
      } else bindings.set(skin.boneInverses, skin)
    }
    node.castShadow = node.receiveShadow = true
    const index = node.morphTargetDictionary?.FlagFlutter
    if (index !== undefined && node.morphTargetInfluences) flags.push({ weights: node.morphTargetInfluences, index })
    if (!building && node.material.name !== 'Faction') return
    node.material = node.material.clone()
    if (ceiling) {
      node.material.clippingPlanes = [ceiling]
      node.material.clipShadows = true
    }
    if (node.material.name === 'Faction') cloth.push(node.material)
    else masonry.push(node.material)
  })
  const mixer = building ? undefined : new AnimationMixer(root)
  const chest = !building && root.getObjectByName('Chest')
  const base = new Quaternion()
  let reacting = false
  let current: AnimationAction | undefined
  function poseBuilding(plane: Plane, pose: BuildingPose | undefined) {
    plane.constant = root.position.y + (pose?.ceiling ?? 100)
    root.rotation.x = pose?.tilt ?? 0
    for (const flag of flags) flag.weights[flag.index] = pose?.flutter ?? 0
    for (const material of masonry) material.color.setScalar(1 - 0.57 * (pose?.soot ?? 0))
  }
  return {
    root,
    sample(motion: Motion | BuildingPose | undefined, phase: number, color: string, reaction = 0) {
      for (const panel of cloth) panel.color.set(color)
      if (ceiling && typeof motion !== 'string') {
        poseBuilding(ceiling, motion)
        return
      }
      if (typeof motion !== 'string' || !mixer) return
      // Undo the additive flinch before sampling. The mixer can reuse the
      // last value when seeking to the same time or changing a pooled actor.
      if (chest && reacting) chest.quaternion.copy(base)
      // The mixer allocates actions lazily and caches them by clip.
      const clip = animations.get(motion)!
      if (current?.getClip() !== clip) {
        current?.stop()
        current = mixer.clipAction(clip).reset().setLoop(LoopOnce, 1).play()
      }
      // Seek the clip directly. A redraw, seek or changed playback speed must
      // never accumulate animation time from a different frame or character.
      current.time = phase * clip.duration
      mixer.update(0)
      reacting = reaction > 0
      if (chest && reacting) {
        base.copy(chest.quaternion)
        chest.rotateX(-0.29 * reaction)
        chest.rotateZ(0.13 * reaction)
      }
    },
    dispose() {
      root.removeFromParent()
      mixer?.stopAllAction()
      mixer?.uncacheRoot(root)
      releaseSkeleton(root)
      for (const panel of cloth) panel.dispose()
      for (const material of masonry) material.dispose()
    },
  }
}

interface Pool {
  actors: ReturnType<typeof instance>[]
  used: number
  model?: GLTF
  animations?: ReturnType<typeof poolAnimations>
  failed?: boolean
}

export function modelLayer(scene: Scene, redraw: () => void, status: (value: ModelStatus) => void) {
  const pools = new Map<string, Pool>()
  const abort = new AbortController()
  const point = new Vector3()
  let detail: UnitDetail = 'high'
  let camera: PerspectiveCamera
  let pending = 0

  async function load(pool: Pool, url: string, building: boolean) {
    if (++pending === 1) status('loading')
    try {
      const response = await fetch(url, { signal: abort.signal })
      if (!response.ok) throw new Error('Replay asset unavailable')
      const asset = await parseModel(await response.arrayBuffer(), building)
      if (abort.signal.aborted) {
        disposeModel(asset)
        return
      }
      pool.model = asset
      pool.animations = poolAnimations(asset)
      redraw()
    } catch {
      pool.failed = true
    } finally {
      if (--pending === 0 && !abort.signal.aborted) {
        const failed = [...pools].filter(([, entry]) => entry.failed).map(([type]) => type)
        status(failed.length ? { failed } : 'ready')
      }
    }
  }

  function poolFor(type: string, url: string, building: boolean) {
    let pool = pools.get(type)
    if (!pool) {
      pool = { actors: [], used: 0 }
      pools.set(type, pool)
      void load(pool, url, building)
    }
    return pool
  }

  return {
    begin(view: PerspectiveCamera, quality: UnitDetail) {
      camera = view
      if (detail === 'low' && quality === 'low') return
      detail = quality
      for (const pool of pools.values()) {
        for (let i = 0; i < pool.used; i++) pool.actors[i].root.visible = false
        // Invisible skinned hierarchies still update every joint matrix.
        // Detach them in Low and reuse the same resources on return.
        if (detail === 'low') for (const actor of pool.actors) actor.root.removeFromParent()
        pool.used = 0
      }
    },
    place(
      type: string,
      [x, y, z]: [number, number, number],
      yaw: number,
      color: string,
      motion?: Motion | BuildingPose,
      phase = 0,
      reaction = 0,
    ) {
      const building = typeof motion !== 'string'
      const url = (building ? buildingUrls : modelUrls).get(type)
      if (!url || detail === 'low') return false
      point.set(x, y + 0.8, z).applyMatrix4(camera.matrixWorldInverse)
      const depth = -point.z
      // High keeps one representation at every zoom. Preload the roster
      // for pans, but only instantiate and animate actors in camera range.
      const outside =
        depth < -1 ||
        Math.abs(point.x) > depth / camera.projectionMatrix.elements[0] + 2 ||
        Math.abs(point.y) > depth / camera.projectionMatrix.elements[5] + 2
      const pool = poolFor(type, url, building)
      if (outside) return true
      if (!pool.model) return false
      if (!pool.actors[pool.used]) {
        const actor = instance(pool.model, type, building, pool.animations!)
        pool.actors.push(actor)
      }
      const actor = pool.actors[pool.used++]
      if (!actor.root.parent) scene.add(actor.root)
      actor.root.visible = true
      actor.root.position.set(x, y, z)
      actor.root.rotation.y = yaw
      actor.sample(motion, phase, color, reaction)
      return true
    },
    dispose() {
      abort.abort()
      for (const pool of pools.values()) {
        for (const actor of pool.actors) actor.dispose()
        if (pool.model) disposeModel(pool.model)
      }
      pools.clear()
    },
  }
}

export type ModelLayer = ReturnType<typeof modelLayer>
