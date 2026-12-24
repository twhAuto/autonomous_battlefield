import { MathUtils, MOUSE, PerspectiveCamera, Vector3 } from 'three'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { cameraSettings } from './settings'
import type { Terrain } from './terrain'

const { clamp, degToRad } = MathUtils

export function battlefieldCamera(canvas: HTMLCanvasElement, terrain: Terrain, requestPaint: () => void) {
  const { cx, cz, halfWidth, halfDepth, height } = terrain
  const { fieldOfView, overview, ground, minDistance, maxDistanceFactor, rotateSpeed, damping, panStep } =
    cameraSettings
  const camera = new PerspectiveCamera(fieldOfView, 1, 0.08, 1000)
  const controls = new OrbitControls(camera, canvas)
  controls.mouseButtons.LEFT = MOUSE.PAN
  controls.mouseButtons.RIGHT = MOUSE.ROTATE
  controls.screenSpacePanning = false
  controls.zoomToCursor = true
  controls.minDistance = minDistance
  controls.minPolarAngle = degToRad(90 - overview.maxElevation)
  controls.rotateSpeed = rotateSpeed
  controls.dampingFactor = damping
  controls.keyPanSpeed = panStep
  controls.listenToKeyEvents(canvas)
  const delta = new Vector3()
  let fitted = true
  let fitDistance = 1
  let dirty = true

  function invalidate() {
    dirty = true
    requestPaint()
  }
  function manual() {
    fitted = false
  }
  controls.addEventListener('change', invalidate)
  controls.addEventListener('start', manual)
  canvas.addEventListener('keydown', manual)

  // Constrain the pivot, translating the camera by the same amount so a pan
  // over uneven terrain never changes the viewing angle.
  function update() {
    if (controls.enableDamping) controls.update()
    if (!dirty) return false
    const { target } = controls
    const x = clamp(target.x, 0, 2 * cx)
    const z = clamp(target.z, 0, 2 * cz)
    delta.set(x, height(x, z) + cameraSettings.focusHeight, z).sub(target)
    target.add(delta)
    camera.position.add(delta)
    const floor = height(camera.position.x, camera.position.z) + cameraSettings.clearance
    if (camera.position.y < floor) {
      camera.position.y = floor
      camera.lookAt(target)
    }
    camera.updateMatrixWorld()
    dirty = false
    return true
  }

  function position(close: boolean) {
    const damp = controls.enableDamping
    controls.enableDamping = false
    controls.update() // consume any residual drag before placing the camera
    fitted = !close
    controls.maxPolarAngle = degToRad(90 - (close ? ground : overview).minElevation)
    if (!close) controls.target.set(cx, height(cx, cz) + cameraSettings.focusHeight, cz)
    camera.position
      .setFromSphericalCoords(
        close ? ground.distance : fitDistance,
        degToRad(90 - (close ? ground : overview).elevation),
        close ? controls.getAzimuthalAngle() : degToRad(overview.bearing),
      )
      .add(controls.target)
    controls.update()
    controls.enableDamping = damp
    dirty = true
  }

  function resize(width: number, viewportHeight: number) {
    camera.aspect = width / viewportHeight
    // Account for the nearer edge appearing larger through a perspective lens.
    const tilt = degToRad(overview.elevation)
    const bearing = degToRad(overview.bearing)
    const horizontal = halfWidth * Math.abs(Math.cos(bearing)) + halfDepth * Math.abs(Math.sin(bearing))
    const depth = halfDepth * Math.abs(Math.cos(bearing)) + halfWidth * Math.abs(Math.sin(bearing))
    const span = Math.max(horizontal / camera.aspect, depth * Math.sin(tilt) + 2)
    fitDistance = depth * Math.cos(tilt) + (span * 1.055) / Math.tan(degToRad(fieldOfView / 2)) + 1.5
    controls.maxDistance = Math.max(ground.distance, fitDistance * maxDistanceFactor)
    camera.far = controls.maxDistance + 400
    camera.updateProjectionMatrix()
    if (fitted) position(false)
    else controls.update()
    dirty = true
  }

  return {
    camera,
    controls,
    update,
    resize,
    fit: () => position(false),
    ground: () => position(true),
    zoom(factor: number) {
      fitted = false
      camera.position.sub(controls.target).divideScalar(factor).add(controls.target)
      controls.update()
    },
    dispose() {
      controls.removeEventListener('change', invalidate)
      controls.removeEventListener('start', manual)
      canvas.removeEventListener('keydown', manual)
      controls.dispose()
    },
  }
}
