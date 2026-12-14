import { DirectionalLight, HemisphereLight, OrthographicCamera, Scene, Vector3, WebGLRenderer, WebGLRenderTarget } from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import type { BattleMap } from '../api/battles'
import { drawDeposits, drawPieces } from './army'
import { canAnimate, prepareFrame, type WorldFrame, type Pose } from './frame'
import { landscape } from './landscape'
import { Miniatures } from './miniatures'

function setupCamera(canvas: HTMLCanvasElement, map: BattleMap) {
  const camera = new OrthographicCamera(-1, 1, 1, -1, .1, 500)
  const controls = new OrbitControls(camera, canvas)
  controls.target.set(Math.sqrt(3) * (map.width - .5) / 2, .65, (map.height - 1) * .75)
  camera.position.copy(controls.target).add(new Vector3(12, 111, 86))
  controls.minPolarAngle = .12
  controls.maxPolarAngle = Math.PI * .445
  controls.minZoom = .68
  controls.maxZoom = 12
  controls.zoomToCursor = true
  controls.screenSpacePanning = false
  controls.rotateSpeed = .58
  controls.keyPanSpeed = 25
  controls.listenToKeyEvents(canvas)
  controls.update()
  controls.saveState()
  return { camera, controls }
}

function frameBoard(camera: OrthographicCamera, map: BattleMap, width: number, height: number) {
  const w = Math.sqrt(3) * (map.width + .5)
  const d = 1.5 * map.height + .5
  const scale = Math.max((w + .15 * d + 1) / width, (.8 * d + .12 * w + 3) / height)
  camera.right = width * scale / 2
  camera.left = -camera.right
  camera.top = height * scale / 2
  camera.bottom = -camera.top
  camera.updateProjectionMatrix()
}

function placeLabels(labels: HTMLElement, poses: Pose[], camera: OrthographicCamera, width: number, height: number) {
  const position = new Vector3()
  const pixels = width * camera.zoom / (camera.right - camera.left)
  labels.dataset.detail = pixels >= 44 ? 'full' : pixels >= 20 ? 'short' : 'small'
  poses.forEach(({ x, z, entity }, i) => {
    const label = labels.children[i] as HTMLElement
    const top = entity.type === 'castle' ? 2.6 : 'income' in entity ? 2.15 : 1.59
    position.set(x, top, z).project(camera)
    const left = Math.round((1 + position.x) * width / 2)
    const bottom = Math.round((1 - position.y) * height / 2)
    label.style.transform = `translate(${left}px, ${bottom}px) translate(-50%, -100%)`
  })
}

// Render only while a tick is animating or the viewport changes. There is no second
// playback timer and no queued work to catch up on after a seek.
export function createWorld(canvas: HTMLCanvasElement, labels: HTMLElement, map: BattleMap, colors: Map<string, string>, fail: () => void) {
  const context = canvas.getContext('webgl2', { antialias: false })
  if (!context) throw new Error('WebGL2 unavailable')
  const renderer = new WebGLRenderer({ canvas, context })
  const scene = new Scene()
  const { camera, controls } = setupCamera(canvas, map)
  // Only the camera can change the terrain. Keep its shaded image behind the
  // miniatures between camera movements, even as the replay advances.
  const ground = new Scene()
  const background = new WebGLRenderTarget(1, 1)
  scene.background = background.texture
  const sun = new DirectionalLight('#ffefd6', 2.22)
  sun.position.set(-6, 9, 4)
  const sky = new HemisphereLight('#ebf6ff', '#b2a9cd', 1.55)
  scene.add(sky, sun)
  ground.add(sky.clone(), sun.clone())
  const terrain = new Miniatures(ground)
  const deposits = new Miniatures(scene)
  const army = new Miniatures(scene)
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
  let frame: WorldFrame | undefined
  let sample: ReturnType<typeof prepareFrame> | undefined
  let start = 0
  let duration = 0
  let request = 0
  let resizeRequest = 0
  let width = 1
  let height = 1

  function paint() {
    cancelAnimationFrame(request)
    if (!frame || !sample) return
    const t = duration ? Math.min(1, (performance.now() - start) / duration) : 1
    try {
      const poses = sample(t)
      drawPieces(army, poses, frame.state, colors, t)
      renderer.render(scene, camera)
      placeLabels(labels, poses, camera, width, height)
      if (t < 1) request = requestAnimationFrame(paint)
    } catch {
      fail()
    }
  }

  function cameraChanged() {
    try {
      renderer.setRenderTarget(background)
      renderer.render(ground, camera)
      renderer.setRenderTarget(null)
      paint()
    } catch {
      fail()
    }
  }

  function resize() {
    width = Math.max(1, canvas.clientWidth)
    height = Math.max(1, canvas.clientHeight)
    renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.5))
    renderer.setSize(width, height, false)
    background.setSize(canvas.width, canvas.height)
    frameBoard(camera, map, width, height)
    cameraChanged()
  }

  function settle() {
    duration = 0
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
    controls.removeEventListener('change', cameraChanged)
    controls.dispose()
    for (const layer of [terrain, deposits, army]) layer.dispose()
    background.dispose()
    renderer.dispose()
    renderer.forceContextLoss()
  }

  try {
    landscape(terrain, map)
    resize()
    observer.observe(canvas)
    reduced.addEventListener('change', settle)
    canvas.addEventListener('webglcontextlost', fail)
    controls.addEventListener('change', cameraChanged)
  } catch (error) {
    dispose()
    throw error
  }

  return {
    show(next?: WorldFrame) {
      const animate = next && !reduced.matches && canAnimate(frame, next)
      sample = next && prepareFrame(next.state, animate ? frame?.state : undefined)
      frame = next
      if (next) drawDeposits(deposits, map, next.state)
      start = performance.now()
      duration = next && animate ? next.duration : 0
      paint()
    },
    fit: () => controls.reset(),
    zoom(factor: number) {
      camera.zoom = Math.max(controls.minZoom, Math.min(controls.maxZoom, camera.zoom * factor))
      camera.updateProjectionMatrix()
      cameraChanged()
    },
    dispose,
  }
}
