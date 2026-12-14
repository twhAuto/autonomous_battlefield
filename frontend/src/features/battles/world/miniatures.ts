// One instanced draw per primitive, regardless of the number of tiles or soldiers.
// Static terrain and animated pieces keep separate buffers.
import {
  BoxGeometry, CircleGeometry, Color, DataTexture, LinearFilter, ConeGeometry, CylinderGeometry, DodecahedronGeometry, IcosahedronGeometry,
  InstancedMesh, Matrix4, MeshBasicMaterial, MeshLambertMaterial, Object3D, Scene,
} from 'three'

const shapes = {
  box: () => new BoxGeometry(),
  hex: () => new CylinderGeometry(1, 1, 1, 6),
  disc: () => new CylinderGeometry(1, 1, 1, 16),
  cone: () => new ConeGeometry(1, 1, 7),
  roof: () => new ConeGeometry(1, 1, 4, 1, false, Math.PI / 4),
  stone: () => new DodecahedronGeometry(1),
  gem: () => new IcosahedronGeometry(1),
  spark: () => new IcosahedronGeometry(1),
  smoke: () => new DodecahedronGeometry(1),
  shade: () => new CircleGeometry(1, 12).rotateX(-Math.PI / 2),
}
type Shape = keyof typeof shapes

function softShadow() {
  const size = 32
  const data = new Uint8Array(size*size*4)
  for (let i = 0; i < size*size; i++) {
    const x = (i%size+.5)*2/size-1
    const z = (Math.floor(i/size)+.5)*2/size-1
    data.set([255,255,255,255*Math.max(0,1-x*x-z*z)**2], 4*i)
  }
  const map = new DataTexture(data,size,size)
  map.magFilter = map.minFilter = LinearFilter
  map.needsUpdate = true
  return new MeshBasicMaterial({ map, transparent: true, opacity: .68, depthWrite: false })
}

export class Miniatures {
  private readonly batches = new Map<Shape, InstancedMesh>()
  private readonly material = new MeshLambertMaterial({ flatShading: true })
  private readonly glow = new MeshBasicMaterial()
  private readonly shade = softShadow()
  private readonly smoke = new MeshBasicMaterial({ transparent: true, opacity: .43, depthWrite: false })
  private readonly brush = new Object3D()
  private readonly base = new Matrix4()
  private readonly color = new Color()

  constructor(private readonly scene: Scene, readonly height: (x: number, z: number) => number) {}

  // Model coordinates are local to the tile or character. Forward is +Z.
  at(x: number, z: number, yaw = 0, fall = 0, offset = 0) {
    this.base.makeRotationY(yaw)
    if (fall) this.base.multiply(new Matrix4().makeRotationX(fall * Math.PI / 2))
    this.base.setPosition(x, this.height(x, z) + fall * .24 + offset, z)
  }

  put(shape: Shape, tint: string, x: number, y: number, z: number,
    width: number, height: number, depth: number, pitch = 0, roll = 0, yaw = 0) {
    let mesh = this.batches.get(shape)
    if (!mesh || mesh.count === mesh.instanceMatrix.count) mesh = this.grow(shape, mesh)
    const brush = this.brush
    brush.position.set(x, y, z)
    brush.scale.set(width, height, depth)
    brush.rotation.set(pitch, yaw, roll)
    brush.updateMatrix()
    mesh.setMatrixAt(mesh.count, brush.matrix.premultiply(this.base))
    mesh.setColorAt(mesh.count, this.color.set(tint))
    mesh.count++
  }

  private paint(shape: Shape) {
    if (shape === 'shade') return this.shade
    if (shape === 'smoke') return this.smoke
    if (shape === 'spark') return this.glow
    return this.material
  }

  private grow(shape: Shape, previous?: InstancedMesh) {
    const count = previous?.count ?? 0
    const material = this.paint(shape)
    const mesh = new InstancedMesh(previous?.geometry ?? shapes[shape](), material, Math.max(32, count * 2))
    mesh.count = count
    mesh.castShadow = mesh.receiveShadow = material === this.material
    // Instances move independently and can cross the entire board in a seek.
    mesh.frustumCulled = false
    if (previous) {
      mesh.instanceMatrix.array.set(previous.instanceMatrix.array)
      mesh.setColorAt(0, this.color)
      mesh.instanceColor!.array.set(previous.instanceColor!.array)
      this.scene.remove(previous)
      previous.dispose()
    }
    this.batches.set(shape, mesh)
    this.scene.add(mesh)
    return mesh
  }

  clear() {
    for (const mesh of this.batches.values()) mesh.count = 0
  }

  commit() {
    for (const mesh of this.batches.values()) {
      mesh.instanceMatrix.needsUpdate = true
      if (mesh.instanceColor) mesh.instanceColor.needsUpdate = true
    }
  }

  dispose() {
    for (const mesh of this.batches.values()) {
      this.scene.remove(mesh)
      mesh.dispose()
      mesh.geometry.dispose()
    }
    this.material.dispose()
    this.shade.map!.dispose()
    this.shade.dispose()
    this.smoke.dispose()
    this.glow.dispose()
  }
}
