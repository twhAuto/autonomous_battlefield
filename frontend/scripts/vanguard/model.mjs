// Original replay character in metres. Rest pose faces +Z, with the soles on Y=0.
import {
  Bone, BufferGeometry, Color, Float32BufferAttribute, Group, MeshStandardMaterial,
  Skeleton, SkinnedMesh, Uint16BufferAttribute, Vector3,
} from 'three'

const steel = '#a3b5c7', rim = '#d6e2e5', iron = '#50617a', dark = '#1b2333'
const gold = '#f0b95e', leather = '#633f2c', mail = '#8493a1', cloth = '#ffffff'
const sides = [-1, 1]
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
const hips = joint('Hips', null, 0, .94)
const chest = joint('Chest', hips, 0, 1.045)
const head = joint('Head', chest, 0, 1.54)
const mantle = joint('Mantle', chest, 0, 1.42, -.155)

const positions = [], colors = [], uv = [], bones = [], weights = []
const armor = [], livery = []
// The four atlas strips hold brushed steel, mail, fabric and hide respectively.
function surface(bone, tint, columns, rows, sample) {
  const team = tint === cloth
  const indices = team ? livery : armor
  const strip = team ? 2 : tint === mail ? 1 : tint === leather ? 3 : 0
  const color = new Color(tint)
  const first = positions.length / 3
  for (let j = 0; j <= rows; j++) {
    for (let i = 0; i <= columns; i++) {
      const u = i / columns, v = j / rows
      const [x, y, z, shade = 1, parentWeight = 0] = sample(u, v, j)
      positions.push(x, y, z)
      colors.push(color.r * shade, color.g * shade, color.b * shade)
      uv.push(u, (strip + .02 + .96 * v) / 4)
      bones.push(joints.indexOf(bone), parentWeight ? joints.indexOf(bone.parent) : 0, 0, 0)
      weights.push(1 - parentWeight, parentWeight, 0, 0)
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
    const a = (u - .5) * 2 * Math.PI
    const p = [x + shift + w * Math.sin(a), y, z + d * Math.cos(a), .78 + .22 * v, mix]
    sculpt?.(p, a, v)
    return p
  })
}

function round(bone, tint, x, y, z, w, h, d, n = 8) {
  const sections = []
  for (let i = 0; i <= 5; i++) {
    const angle = Math.PI * (i / 5 - .5)
    sections.push([y + h * Math.sin(angle), w * Math.cos(angle), d * Math.cos(angle), z])
  }
  loft(bone, tint, x, sections, n)
}

function band(bone, tint, x, y, z, w, h, d) {
  loft(bone, tint, x, [
    [y - h / 2, w * .93, d * .93, z], [y - h * .32, w, d, z],
    [y + h * .32, w, d, z], [y + h / 2, w * .93, d * .93, z],
  ], 16)
}

function helmet() {
  loft(head, mail, 0, [[1.46,.19,.16], [1.54,.13,.119], [1.625,.116,.102]], 24)
  loft(head, dark, 0, [[1.565,.095,.11,.011], [1.69,.133,.127,.016], [1.738,.105,.109,.016]], 22)
  loft(head, steel, 0, [
    [1.686,.142,.159], [1.716,.144,.156], [1.779,.12,.133],
    [1.813,.08,.095], [1.835,.043,.055], [1.84,0,0],
  ], 28, (p, a, v) => { p[1] -= .105 * (1 - v) ** 2 * Math.max(0, -Math.cos(a)) })
  // The dark gap between the brow and the ridged visor is the eye slit.
  loft(head, gold, 0, [[1.683,.144,.164], [1.69,.147,.165], [1.702,.146,.161]], 28,
    (p, a) => { p[1] -= .104 * Math.max(0, -Math.cos(a)) })
  loft(head, steel, 0, [
    [1.521,.063,.085,.032], [1.544,.112,.126,.019], [1.624,.139,.16,.008], [1.662,.142,.154],
  ], 24, (p, a, v) => {
    p[2] += .051 * Math.max(0, 1 - Math.abs(a) * 1.4)
    p[1] += .06 * (1 - v) * Math.max(0, -Math.cos(a))
  })
  loft(head, gold, 0, [[1.542,.006,.009,.19],[1.625,.012,.009,.217],[1.702,.013,.011,.16],[1.77,.01,.009,.143],[1.8,.008,.008,.111],[1.83,.005,.006,.062]], 8)
  for (const side of sides) {
    round(head, gold, side * .139, 1.669, 0, .014, .024, .024)
    round(head, iron, side * .15, 1.669, 0, .007, .013, .013)
    for (const i of [1, 2, 3]) {
      const x = i * .024
      round(head, dark, x * side, 1.607, .216 - i * .022, .006, .023, .008, 6)
    }
  }
  band(head, gold, 0, 1.832, 0, .038, .05, .043)
  // Swept crest. Strands taper towards the back of the helm.
  for (let i = -2; i <= 2; i++) {
    const offset = i * .014
    surface(head, cloth, 7, 14, (u, t) => {
      const a = u * Math.PI * 2
      const r = (.015 + .022 * Math.sin(t * Math.PI)) * (1 - t ** 5)
      return [offset * (1 + t) + Math.sin(a) * r, 1.84 + .157 * Math.sin(t * 3.65) + r * Math.cos(a) * t - Math.abs(offset),
        .025 - .35 * t ** 1.45 + r * Math.cos(a), .62 + .38 * Math.cos(i + t * 4) ** 2]
    })
  }
}

function torso() {
  loft(chest, mail, 0, [[.93,.181,.14,0,0,1], [1.12,.167,.124], [1.4,.247,.147], [1.49,.208,.12]], 22)
  loft(chest, steel, 0, [
    [1.02,.173,.135,0,0,.85], [1.14,.175,.142], [1.33,.239,.181,.014],
    [1.411,.245,.173,.01], [1.47,.21,.136], [1.51,.117,.103],
  ], 24)
  for (let i = 0; i < 3; i++) {
    band(chest, iron, 0, 1.11 + .042 * i, .004, .182 + i * .013, .053, .147 + i * .008)
    band(chest, rim, 0, 1.127 + .042 * i, .004, .185 + i * .013, .009, .15 + i * .008)
  }
  band(chest, iron, 0, 1.49, 0, .167, .052, .148)
  band(chest, gold, 0, 1.513, 0, .169, .011, .149)
  // Tabard and separate embroidered edges follow the breastplate.
  for (const side of [0, -1, 1]) {
    surface(chest, side ? gold : cloth, 10, 6, (u, v, j) => {
      const w = .102 + .015 * v
      const x = side ? side * (w + (u - .5) * .012) : w * (u * 2 - 1)
      const z = [.159, .184, .187, .204, .194, .168, .124][j]
      return [x, [1.059,1.205,1.27,1.33,1.397,1.445,1.491][j], z - 1.4*x*x + (side ? .003 : 0), 1, j ? 0 : .15]
    })
  }
  // Four-point sun heraldry on the tabard.
  for (let i = 0; i < 8; i++) {
    const a = i * Math.PI / 4
    surface(chest, gold, 2, 3, (u, v) => {
      const l = v * (i % 2 ? .049 : .085)
      const w = (u - .5) * .036 * (1 - v)
      const x = l * Math.sin(a) + w * Math.cos(a)
      const y = l * Math.cos(a) - w * Math.sin(a)
      return [x, 1.334 + y, .21 - .21 * Math.abs(y) - 1.5 * x*x]
    })
  }
  round(chest, rim, 0, 1.334, .211, .02,.021,.008)
  band(hips, leather, 0, 1.043, 0, .197, .076, .173)
  band(hips, gold, 0, 1.072, 0, .198, .008, .174)
  round(hips, gold, 0, 1.04, .177, .049,.037,.015)
  round(hips, iron, 0, 1.04, .189, .034,.022,.009)
  loft(hips, mail, 0, [[.857,.212,.139], [.957,.195,.133], [1.06,.171,.126]], 20)
  // A split tunic leaves room for the thigh plates to articulate.
  for (const s of sides) {
    const leg = joints.find(b => b.name === 'Thigh' + s)
    surface(leg, cloth, 10, 8, (u,v) => {
      const x = .083 * s + (u-.5) * .163
      return [x, .776+.236*v+.04*Math.abs(x), .197-.038*v-1.4*x*x, .85+.15*Math.sin(u*6), v**2]
    })
  }
  for (const side of sides) {
    round(chest, gold, side*.155, 1.437, .133, .039,.039,.025)
    round(chest, iron, side*.155, 1.437, .155, .024,.024,.009)
    round(hips, leather, side*.191, .98, .066, .046,.076,.058)
  }
  // Fabric is weighted progressively from the shoulders to the free hem.
  for (const trim of [false, true]) {
    surface(mantle, trim ? gold : cloth, 24, 10, (u,v) => {
      const t = trim ? .04 + .025*v : v
      const x = 2*u-1, hem = 1-t
      const fold = Math.sin(x * 15 + t) * .023 + Math.sin(x * 8) * .018
      return [x * (.186 + .096 * hem), 1.488 - hem * (.82 - .07 * x*x),
        -.161 - .209 * hem + fold * (.24 + hem) + .062*x*x - (trim ? .005 : 0),
        .76 + .2*Math.cos(x*15+t), t*t]
    })
  }
}

function sword(hand, x) {
  const prop = joint('Sword', hand, x, .818, .079)
  const { y, z } = points.get(prop)
  band(prop, leather, x, y, z, .026, .292, .026)
  round(prop, gold, x, y - .146, z, .046, .047, .036)
  round(prop, cloth, x, y - .146, z + .029, .026, .025, .012)
  for (const side of sides) {
    loft(prop, gold, x, [
      [y + .091,.019,.022,z,side * .156], [y + .12,.047,.028,z,side * .129],
      [y + .137,.087,.031,z,side * .083], [y + .16,.049,.028,z,side * .045],
    ], 8)
    // Separate facets keep the silver silhouette legible from either side.
    const widths = [.055, .054, .036, .029, 0]
    const heights = [.138, .231, .749, .824, .95]
    const profile = [[-1,0], [-.77,.012], [0,.024], [.77,.012], [1,0]]
    const tints = [rim, '#a8c4df', '#eff8ff', rim]
    tints.forEach((tint, i) => {
      surface(prop, tint, 1, 4, (u, v, row) => {
        const [w, d] = profile[i + u]
        return [x + side * w * widths[row], y + heights[row], z + side * d * (1 - v ** 6)]
      })
    })
    round(prop, gold, x, y + .142, z + side * .022, .052, .057, .023)
    round(prop, cloth, x, y + .142, z + side * .044, .029, .031, .012)
  }
}

function shield(hand, x) {
  const prop = joint('Shield', hand, x, .818, .079)
  const { y, z } = points.get(prop)
  band(prop, leather, x, y, z, .028, .24, .028)
  for (const side of sides) round(prop, iron, x, y + side * .104, z + .062, .027, .023, .085)

  // Scale the same curved outline for the backing, raised rim and painted field.
  const outline = [[0,.37], [.15,.35], [.294,.31], [.29,.085], [.265,-.07],
    [.21,-.2], [.12,-.325], [0,-.422]]
  const border = [...outline, ...outline.slice(0,-1).reverse().map(([u,v]) => [-u,v])]
  const face = (u, v, depth) => [x + u, y + v, z + depth - .67*u*u]
  function ring(tint, inner, outer, from, to) {
    surface(prop, tint, border.length - 1, 8, (u, v) => {
      const [a,b] = border[Math.round(u * (border.length - 1))]
      const r = inner + (outer - inner) * v
      return face(a*r, b*r, from + (to - from)*v)
    })
  }
  ring(leather, 1, 0, .116, .116)
  ring(iron, 1, 1, .116, .152)
  ring(gold, .94, 1, .165, .152)
  ring(iron, .87, .94, .159, .165)
  ring(gold, .845, .87, .153, .159)
  ring(cloth, 0, .845, .153, .153)
  for (const [a,b] of border.slice(0,-1)) {
    round(prop, gold, ...face(.905*a, .905*b, .164), .011, .011, .01, 6)
  }
  // Echo the tabard's sun motif in relief.
  for (let i = 0; i < 8; i++) {
    const a = i * Math.PI / 4
    surface(prop, gold, 2, 5, (u,v) => {
      const r = v * (i % 2 ? .152 : .222)
      const w = (u - .5) * .115 * (1 - v)
      return face(r * Math.sin(a) + w * Math.cos(a), r * Math.cos(a) - w * Math.sin(a),
        .161 + (1 - v) * Math.sin(u * Math.PI) * .035)
    })
  }
  round(prop, gold, x, y, z + .184, .069, .069, .029, 12)
  round(prop, steel, x, y, z + .202, .05, .05, .027, 12)
}

function arm(s) {
  const x = s * .298
  const upper = joint('Arm' + s, chest, .252*s, 1.433)
  const lower = joint('Elbow' + s, upper, x, 1.122, -.018)
  const hand = joint('Hand' + s, lower, x, .875, .058)
  loft(upper, mail, x, [[1.095,.068,.065,-.016],[1.22,.08,.083,-.019],[1.389,.098,.105,0,-s*.026]], 16)
  for (const i of [0, 1, 2]) {
    const y = 1.253 + i * .065
    const r = .095 + .013 * i
    const center = x - s * .014 * i
    loft(upper, i === 2 ? steel : iron, center, [
      [y,r,.117], [y+.02,r+.005,.124], [y+.089,r-.01,.105], [y+.142,.04,.046], [y+.15,0,0],
    ], 18, (p,a,v) => { p[1] += .028 * Math.cos(a) ** 2 * (1-v) })
    band(upper, i === 2 ? gold : rim, center, y+.017, 0, r+.007, .021, .124)
    round(upper, gold, center+s*(r+.003), y+.042, 0, .01,.011,.011, 6)
  }
  band(upper, leather, x, 1.178, -.018, .081, .041, .086)
  round(lower, iron, x, 1.122, -.017, .086,.082,.084, 12)
  round(lower, steel, x + .058*s, 1.122, -.034, .044,.067,.072)
  loft(lower, steel, x, [[.863,.052,.053,.064],[.935,.062,.062,.041],[1.056,.085,.083],[1.104,.074,.07,-.015]], 14)
  band(lower, gold, x, 1.055, 0, .087, .019, .085)
  band(lower, iron, x, .921, .047, .068, .042, .065)
  round(hand, leather, x, .823, .079, .057,.086,.062)
  for (const i of [0,1,2,3]) {
    round(hand, iron, x, .789, .041+i*.027, .055,.041,.019, 6)
  }
  round(hand, leather, x-s*.037, .828, .113, .033,.037,.043)
  round(hand, steel, x+s*.04, .832, .074, .025,.053,.066)
  if (s === -1) sword(hand, x)
  else shield(hand, x)
}

function leg(s) {
  const x = .115 * s
  const thigh = joint('Thigh'+s, hips, x, .94)
  const calf = joint('Knee'+s, thigh, x, .533)
  const foot = joint('Foot'+s, calf, x, .118)
  loft(thigh, dark, x, [[.48,.071,.071], [.64,.078,.086], [.887,.111,.116], [.946,.107,.109]], 14)
  loft(thigh, steel, x, [[.574,.085,.09], [.619,.091,.096], [.787,.118,.13], [.86,.11,.124]], 14)
  band(thigh, leather, x, .672, 0, .105, .033, .113)
  band(thigh, gold, x, .69, 0, .106, .01, .115)
  round(calf, iron, x, .531, .01, .098,.099,.104, 12)
  round(calf, steel, x, .531, .079, .09,.085,.055, 12)
  round(calf, gold, x + s * .088, .538, .035, .016,.022,.023)
  loft(calf, steel, x, [[.146,.058,.061], [.217,.064,.072], [.37,.085,.09,-.009], [.479,.081,.085]], 14,
    (p,a) => { p[2] += .022*Math.max(0, 1-Math.abs(a)*2) })
  for (const y of [.185,.433]) {
    const r = y < .4 ? .069 : .092
    band(calf, leather, x, y, 0, r, .034, r+.008)
    round(calf, gold, x+s*r, y, 0, .012,.014,.018)
  }
  loft(foot, leather, x, [
    [.004,.077,.142,.059], [.032,.086,.165,.069], [.075,.085,.157,.066],
    [.127,.073,.086,.008], [.177,.067,.071],
  ], 14)
  band(foot, dark, x, .023, .07, .089, .036, .169)
  for (const i of [0,1,2]) {
    round(foot, i === 1 ? iron : steel, x, .068+i*.017, .184-i*.044, .081,.037,.055, 10)
  }
}

export function vanguard() {
  helmet()
  for (const s of sides) { arm(s); leg(s) }
  torso()
  const geometry = new BufferGeometry()
  geometry.setAttribute('position', new Float32BufferAttribute(positions, 3))
  geometry.setAttribute('color', new Float32BufferAttribute(colors, 3))
  geometry.setAttribute('uv', new Float32BufferAttribute(uv, 2))
  geometry.setAttribute('skinIndex', new Uint16BufferAttribute(bones, 4))
  geometry.setAttribute('skinWeight', new Float32BufferAttribute(weights, 4))
  geometry.setIndex([...armor, ...livery])
  geometry.addGroup(0, armor.length, 0)
  geometry.addGroup(armor.length, livery.length, 1)
  geometry.computeVertexNormals()
  const materials = [
    new MeshStandardMaterial({ name: 'Harness', roughness: .51, metalness: .32, vertexColors: true }),
    new MeshStandardMaterial({ name: 'Faction', roughness: .91, vertexColors: true }),
  ]
  const mesh = new SkinnedMesh(geometry, materials)
  mesh.name = 'Vanguard'
  const root = new Group()
  root.add(hips, mesh)
  root.updateMatrixWorld()
  mesh.bind(new Skeleton(joints))
  return root
}
