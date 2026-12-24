import { PCFSoftShadowMap, Scene, Vector3, WebGLRenderer, type PerspectiveCamera } from 'three'
import type { BattleMap } from '../api/battles'
import { drawDeposits, drawPieces } from './army'
import { atmosphere } from './atmosphere'
import { backdrop } from './backdrop'
import { battlefieldCamera } from './camera'
import { sitesFor, type Sites } from './construction'
import { canAnimate, prepareFrame, type WorldFrame, type Pose } from './frame'
import { landscape } from './landscape'
import { Miniatures } from './miniatures'
import { buildingHeights, defaultLighting, lighting, unitSettings, type LightingId, type UnitDetail } from './settings'
import { terrainFor, type Terrain } from './terrain'
import { modelLayer, type ModelStatus } from './models'

function markerDetail(pixels: number) {
  if (pixels >= 44) return 'full'
  return pixels >= 20 ? 'short' : 'small'
}

function placeLabels(
  labels: HTMLElement,
  poses: Pose[],
  camera: PerspectiveCamera,
  terrain: Terrain,
  width: number,
  height: number,
) {
  const position = new Vector3()
  const scale = (height * camera.projectionMatrix.elements[5]) / 2
  poses.forEach(({ x, z, entity }, i) => {
    const label = labels.children[i] as HTMLElement
    const top =
      'income' in entity
        ? (buildingHeights.get(entity.type) ?? 2.15)
        : (unitSettings.markerHeight.get(entity.type) ?? 1.67)
    position.set(x, terrain.height(x, z) + top, z).applyMatrix4(camera.matrixWorldInverse)
    const pixels = scale / -position.z
    position.applyMatrix4(camera.projectionMatrix)
    const hidden = position.z < -1 || position.z > 1
    if (label.hidden !== hidden) label.hidden = hidden
    if (hidden) return
    const detail = markerDetail(pixels)
    if (label.dataset.detail !== detail) label.dataset.detail = detail
    const left = Math.round(((1 + position.x) * width) / 2)
    const bottom = Math.round(((1 - position.y) * height) / 2)
    const transform = `translate(${left}px, ${bottom}px) translate(-50%, -100%)`
    if (label.style.transform !== transform) label.style.transform = transform
  })
}

// Render only while a tick is animating or the viewport changes. There is no second
// playback timer and no queued work to catch up on after a seek.
export function createWorld(
  canvas: HTMLCanvasElement,
  labels: HTMLElement,
  map: BattleMap,
  colors: Map<string, string>,
  fail: () => void,
  modelStatus: (value: ModelStatus) => void = () => {},
) {
  const context = canvas.getContext('webgl2', { antialias: false })
  if (!context) throw new Error('WebGL2 unavailable')
  const renderer = new WebGLRenderer({ canvas, context })
  renderer.localClippingEnabled = true
  renderer.shadowMap.enabled = true
  renderer.shadowMap.type = PCFSoftShadowMap
  const scene = new Scene()
  const ground = new Scene()
  const terrain = terrainFor(map)
  const land = landscape(ground, map, terrain)
  const light = atmosphere(ground, scene, terrain, land.noise)
  const background = backdrop(scene, land.surface)
  const deposits = new Miniatures(scene, terrain.height)
  const army = new Miniatures(scene, terrain.height)
  const models = modelLayer(scene, schedule, modelStatus)
  let quality: UnitDetail = 'high'
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
  let frame: WorldFrame | undefined
  let sites: Sites | undefined
  let sample: ReturnType<typeof prepareFrame> | undefined
  let start = 0
  let duration = 0
  let request = 0
  let resizeRequest = 0
  let width = 1
  let height = 1
  let refresh = true
  let preset = lighting[defaultLighting]
  const view = battlefieldCamera(canvas, terrain, schedule)
  const { camera, controls } = view

  function schedule() {
    if (!request && frame) request = requestAnimationFrame(paint)
  }

  function paint() {
    cancelAnimationFrame(request)
    request = 0
    if (!frame || !sample) return
    const end = frame.final && sites ? sites.end : 1
    const elapsed = duration ? Math.min(end, (performance.now() - start) / duration) : end
    const t = Math.min(1, elapsed)
    try {
      if (view.update() || refresh) {
        const distance = controls.getDistance()
        const pixels = (height * camera.projectionMatrix.elements[5]) / (2 * distance)
        const detailed = quality === 'high' && pixels >= terrain.style.detailedShadowPixels
        land.detail(detailed, quality)
        light.focus(controls.target, distance, detailed)
        background.shadows.visible = detailed
        background.draw(renderer, ground, camera)
        refresh = false
      }
      const poses = sample(t)
      models.begin(camera, quality)
      drawPieces(army, models, poses, frame.state, colors, elapsed, {
        distantSun: background.shadows.visible ? undefined : preset,
        sites,
      })
      renderer.render(scene, camera)
      if (!labels.hidden) placeLabels(labels, poses, camera, terrain, width, height)
      if (elapsed < end) schedule()
    } catch {
      fail()
    }
  }

  function resize() {
    width = Math.max(1, canvas.clientWidth)
    height = Math.max(1, canvas.clientHeight)
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, terrain.style.maxPixelRatio))
    renderer.setSize(width, height, false)
    background.resize(canvas.width, canvas.height)
    view.resize(width, height)
    paint()
  }

  function settle() {
    controls.enableDamping = !reduced.matches
    if (reduced.matches) controls.update()
    duration = 0
    if (frame) sites = sitesFor(frame.state)
    paint()
  }

  const observer = new ResizeObserver(() => {
    cancelAnimationFrame(resizeRequest)
    resizeRequest = requestAnimationFrame(resize)
  })

  function dispose() {
    cancelAnimationFrame(request)
    cancelAnimationFrame(resizeRequest)
    observer.disconnect()
    reduced.removeEventListener('change', settle)
    canvas.removeEventListener('webglcontextlost', fail)
    for (const layer of [view, models, deposits, army, background, land, light]) layer.dispose()
    renderer.dispose()
    renderer.forceContextLoss()
  }

  try {
    light.apply(preset)
    controls.enableDamping = !reduced.matches
    resize()
    observer.observe(canvas)
    reduced.addEventListener('change', settle)
    canvas.addEventListener('webglcontextlost', fail)
  } catch (error) {
    dispose()
    throw error
  }

  return {
    show(next?: WorldFrame) {
      // Playback automatically stops as soon as the last tick arrives.
      // Finish that tick's destruction without advancing the replay clock.
      if (
        next?.final &&
        duration &&
        !next.duration &&
        frame?.state === next.state &&
        frame.seekVersion === next.seekVersion
      )
        return
      const animate = next && !reduced.matches && canAnimate(frame, next)
      const prior = animate ? frame?.state : undefined
      sample = next && prepareFrame(next.state, prior)
      sites = next && sitesFor(next.state, prior, sites)
      frame = next
      if (next) drawDeposits(deposits, map, next.state)
      start = performance.now()
      duration = next && animate ? next.duration : 0
      paint()
    },
    refreshMarkers: schedule,
    setDetail(next: UnitDetail) {
      if (quality === next) return
      quality = next
      light.refreshScenery()
      refresh = true
      paint()
    },
    setLighting(id: LightingId) {
      preset = lighting[id]
      light.apply(preset)
      refresh = true
      paint()
    },
    fit() {
      view.fit()
      paint()
    },
    ground() {
      view.ground()
      paint()
    },
    zoom(factor: number) {
      view.zoom(factor)
      paint()
    },
    dispose,
  }
}
