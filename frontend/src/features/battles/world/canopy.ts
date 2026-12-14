// Procedural foliage for High detail. The texture is local to each curved
// bough, never a camera-facing picture of a tree.
import {
  BufferGeometry, DataTexture, DoubleSide, Float32BufferAttribute, LinearFilter,
  LinearMipmapLinearFilter, MeshLambertMaterial,
} from 'three'
import { variation } from './terrain'

const size = 192
type Point = [number,number,number]
const circle = 2*Math.PI

function spray(pine: boolean) {
  const pixels = new Uint8Array(size*size*4)
  // Transparent texels retain neutral color for mip filtering at the tree line.
  pixels.fill(255)
  for (let i = 3; i < pixels.length; i += 4) pixels[i] = 0

  // Tapered strokes form the twig, side shoots and their leaves.
  function stroke(x: number, y: number, dx: number, dy: number, width: number, light: number, wood = false) {
    const length = Math.hypot(dx,dy)
    const steps = Math.ceil(length*1.6)
    for (let i = 0; i <= steps; i++) {
      const t = i/steps
      const radius = width*(wood ? 1-.76*t : Math.sin(Math.PI*t)**.67)
      for (let n = -radius; n <= radius; n += .72) {
        const u = Math.round(x+t*dx+n*dy/length)
        const v = Math.round(y+t*dy-n*dx/length)
        if (u<0 || u>=size || v<0 || v>=size) continue
        const offset = 4*(v*size+u)
        const tone = Math.min(255,light*(.82+.18*t)*(n<0 ? .91 : 1.05))
        pixels[offset] = tone
        pixels[offset+1] = wood ? tone*.78 : tone
        pixels[offset+2] = wood ? tone*.54 : tone
        pixels[offset+3] = 255
      }
    }
  }
  stroke(96,1,0,177,4.5,116,true)
  const rows = pine ? 19 : 11
  for (let i=0; i<rows; i++) for (const s of [-1,1]) {
    const a = variation(i,s)
    const t = (i+.34*a)/rows
    const y = 4+t*150
    const dx = s*(22+56*Math.sin(Math.PI*(.1+.9*t))**.6)*(.69+.28*a)
    const dy = 28 + 13*variation(s,i)
    stroke(96,y,dx,dy,1.8,126,true)
    const count = pine ? 21 : 12
    for (let j=0; j<count; j++) {
      const v = variation(i*count+j,s+13)
      const along = j/count
      const angle = (j%2 ? 1 : -1)*(.42+v*.89)
      const len = (pine ? 13 : 19)*(.66+variation(j,i)*.57)
      const ux = dx/Math.hypot(dx,dy), uy = dy/Math.hypot(dx,dy)
      stroke(96+dx*along,y+dy*along,
        len*(ux*Math.cos(angle)+uy*Math.sin(angle)), len*(uy*Math.cos(angle)-ux*Math.sin(angle)),
        pine ? 1.24 : 4.86, 154+69*v+24*t)
    }
  }
  const map = new DataTexture(pixels,size,size)
  map.magFilter = LinearFilter
  map.minFilter = LinearMipmapLinearFilter
  map.generateMipmaps = true
  map.needsUpdate = true
  return map
}

function branches(pine: boolean, distant: boolean) {
  const positions: number[] = [], colors: number[] = [], uv: number[] = [], indices: number[] = []
  // Each branch slopes away from its stem, twists and droops at the tip.
  function bough(root: Point, angle: number, length: number, width: number, rise: number, twist: number, tint: number) {
    const count = distant ? 1 : 3
    const start = positions.length/3
    const cos = Math.cos(angle), sin = Math.sin(angle)
    for (let i=0; i<=count; i++) {
      const t = i/count
      const r = length*t
      const y = root[1]+rise*t+.19*length*Math.sin(t*Math.PI)
      for (const side of [-1,1]) {
        const spread = side*width*(.74+.26*t)
        const span = spread*Math.cos(twist)
        positions.push(root[0]+cos*r-sin*span, y+spread*Math.sin(twist), root[2]+sin*r+cos*span)
        const shade = tint*(.58+.71*t)
        colors.push(shade,shade,shade)
        uv.push(side<0 ? 0 : 1,t)
      }
      if (i) {
        const a = start + 2*i
        indices.push(a-2,a-1,a, a,a-1,a+1)
      }
    }
  }

  const tiers = pine ? (distant ? 7 : 12) : (distant ? 4 : 7)
  for (let i=0; i<tiers; i++) {
    const t = i/tiers
    const number = pine ? (distant ? 8 : 14) : (distant ? 10 : 16)
    for (let j=0; j<number; j++) {
      const v = variation(i,j)
      const a = (j+.46*v)*circle/number+i*2.4
      const twist = (variation(j+31,i)-.5)*(pine ? 1.5 : 2.46)
      const tint = .92+.5*t+.38*variation(i+10,j)
      if (pine) {
        const span = (.395-.339*t)*(.735+.36*v)
        const y = .42+.877*t+.062*v
        bough([0,y,0],a,span,.46*span,-.231+.18*t+.075*v,twist,tint)
      } else {
        const spread = Math.sin((.21+.74*t)*Math.PI)
        const r = spread*(.3+.15*v)
        const origin: Point = [.066*Math.cos(i*2.4),.54+.51*t+.105*v,.057*Math.sin(i*2.4)]
        bough(origin,a,r,.18+.074*v,-.153+.34*t+.103*v,twist,tint)
      }
    }
  }
  // A tuft of upright shoots closes the tip above the highest radial tier.
  if (pine) {
    for (let i = 0; i < 7; i++) {
      bough([0,1.081,0],i*2.4,.032+.092*variation(i,24),.052,.246-.093*variation(i,11),i*.7,1.54)
    }
  }
  const tree = new BufferGeometry()
  tree.setAttribute('position', new Float32BufferAttribute(positions,3))
  tree.setAttribute('color', new Float32BufferAttribute(colors,3))
  tree.setAttribute('uv', new Float32BufferAttribute(uv,2))
  tree.setIndex(indices)
  tree.computeVertexNormals()
  return tree
}

export function canopy(pine: boolean, distant: boolean) {
  const geometry = branches(pine,distant)
  const material = new MeshLambertMaterial({
    map: spray(pine), alphaTest: .32, side: DoubleSide, vertexColors: true,
    emissive: pine ? '#102014' : '#20290e',
  })
  return { geometry, material }
}
