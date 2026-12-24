// The infantry and mounted riders share a rest pose and joint names. Their
// proportions, dress, headgear and equipment are authored in the bind pose.
import { cloth, dark, gold, iron, leather, mail, rim, sides, steel } from './rig.mjs'
import { equipment } from './equipment.mjs'

const linen = '#f6ebce'
const bronze = '#be7950'
const pine = '#26644d'
const indigo = '#334065'
const charcoal = '#3d3541'

// Primary fabric, outer layer, headgear, mantle length.
const costume = {
  striker: [charcoal, bronze, 'wrap', 0.47],
  pikeman: [mail, steel, 'spire', 0.64],
  ranger: [pine, leather, 'hood', 0.83],
  herbalist: [linen, pine, 'hood', 0.54],
  scout: ['#347b81', charcoal, 'wrap', 0.61],
  engineer: ['#ba7d46', leather, 'goggles', 0.24],
  crossbowman: [indigo, iron, 'kettle', 0.51],
  gunner: ['#762f41', charcoal, 'hat', 0.68],
  raider_cavalry: ['#803f35', bronze, 'wrap', 0.55],
  heavy_cavalry: [mail, steel, 'crown', 0.62],
}

function face(r, head, type, fabric, coat, cap) {
  const { round, loft, stroke, band } = r
  const mask = cap === 'crown' || cap === 'spire'
  const skin = type === 'scout' || type === 'engineer' ? '#ad6745' : '#dfa574'
  round(head, dark, 0, 1.663, -0.023, cap === 'hood' ? 0.11 : 0.142, 0.154, 0.113, 14)
  round(head, mask ? dark : skin, 0, 1.651, 0.026, 0.109, 0.15, 0.12, 16)
  for (const s of sides) {
    if (!mask) {
      round(head, dark, s * 0.043, 1.668, 0.139, 0.013, 0.017, 0.008)
      stroke(head, leather, [s * 0.018, 1.694, 0.143], [s * 0.075, 1.709, 0.125], 0.009)
    }
    if (cap === 'goggles') {
      round(head, gold, s * 0.06, 1.69, 0.135, 0.062, 0.06, 0.03, 12)
      round(head, '#28546b', s * 0.06, 1.69, 0.151, 0.048, 0.047, 0.029, 12)
      round(head, rim, s * 0.06 - 0.012, 1.704, 0.177, 0.013, 0.01, 0.006)
    }
  }
  if (!mask) round(head, skin, 0, 1.632, 0.143, 0.02, 0.028, 0.018)
  const scarf = mask ? steel : cap === 'wrap' ? charcoal : cloth
  loft(
    head,
    scarf,
    0,
    [
      [1.47, 0.147, 0.13],
      [1.525, 0.146, 0.156],
      [1.58, 0.13, 0.162],
      [mask ? 1.65 : 1.618, 0.128, 0.158],
    ],
    20,
    (p, a, v) => {
      p[2] += 0.028 * v * Math.max(0, 1 - Math.abs(a))
      p[1] += 0.035 * (1 - Math.cos(a)) * v
    },
  )
  if (mask) {
    for (const s of sides) {
      round(head, gold, s * 0.142, 1.664, 0, 0.022, 0.038, 0.037)
      for (const i of [1, 2, 3]) round(head, dark, s * i * 0.023, 1.602, 0.18 - i * 0.011, 0.006, 0.022, 0.008, 5)
    }
    stroke(head, gold, [0, 1.57, 0.18], [0, 1.74, 0.16], 0.011)
  }
  if (cap === 'hood') {
    // A deep folded cowl with a cutaway at the face.
    const hood = type === 'herbalist' ? pine : fabric
    for (const trim of [false, true]) {
      r.surface(head, trim ? gold : hood, 24, 8, (u, v) => {
        const a = (u - 0.5) * 2 * Math.PI
        const lift = Math.max(0, Math.cos(a)) ** 2
        const t = trim ? 0.02 * v : v
        const w = 0.207 * (1 - t ** 2.6) * (1 - 0.09 * Math.sin(t * 4.5))
        return [
          w * Math.sin(a),
          1.475 + 0.412 * t + 0.264 * lift * (1 - t),
          -0.03 + w * Math.cos(a) - 0.118 * t ** 3 + 0.053 * lift * (1 - t) + (trim ? 0.004 : 0),
        ]
      })
    }
    if (type === 'herbalist')
      for (const s of sides) {
        stroke(head, pine, [s * 0.12, 1.59, 0.096], [s * 0.205, 1.82, 0.053], 0.055, 0.004, 5)
        round(head, linen, s * 0.141, 1.667, 0.113, 0.037, 0.035, 0.028)
      }
  } else {
    const hat = mask || cap === 'kettle' ? steel : coat
    const brim = cap === 'hat' ? 0.306 : cap === 'kettle' ? 0.237 : 0.16
    const top = cap === 'spire' ? 1.976 : cap === 'hat' ? 1.89 : 1.836
    loft(
      head,
      hat,
      0,
      [
        [1.69, brim, brim + 0.014],
        [1.72, brim * 0.95, brim],
        [1.749, 0.148, 0.154],
        [1.808, 0.122, 0.135],
        [top, 0.024, 0.028],
        [top + 0.005, 0, 0],
      ],
      20,
      (p, a, v) => {
        if (cap === 'hat') p[1] += 0.094 * Math.sin(a) ** 2 * (1 - v)
      },
    )
    band(head, cap === 'wrap' ? cloth : gold, 0, 1.748, 0, 0.155, 0.043, 0.159)
    if (cap === 'crown') {
      for (const s of [-1, 0, 1])
        stroke(head, gold, [s * 0.105, 1.739, 0.1], [s * 0.142, 1.964 - 0.06 * Math.abs(s), 0.073], 0.05, 0, 5)
    }
    if (['wrap', 'hat', 'crown'].includes(cap)) {
      const side = type === 'striker' ? -1 : 1
      const count = cap === 'crown' ? 5 : type === 'scout' ? 1 : 3
      for (let i = 0; i < count; i++) {
        const x = side * (0.088 + 0.019 * i)
        loft(
          head,
          i === 1 ? linen : cloth,
          x,
          [
            [1.74, 0.017, 0.02, -0.03],
            [1.86, 0.031, 0.051, -0.082, side * 0.032],
            [1.995, 0.024, 0.055, -0.204, side * (0.046 + i * 0.01)],
            [2.046 - 0.029 * i, 0, 0, -0.325, side * (0.062 + i * 0.014)],
          ],
          7,
        )
      }
    }
  }
}

function dress(r, parts, type, fabric, coat, length) {
  const { hips, chest, mantle, thighs } = parts
  const { loft, band, round, surface, stroke } = r
  loft(
    chest,
    fabric,
    0,
    [
      [0.95, 0.184, 0.141, 0, 0, 1],
      [1.13, 0.17, 0.129],
      [1.32, 0.22, 0.162],
      [1.415, 0.232, 0.142],
      [1.49, 0.173, 0.109],
      [1.54, 0.097, 0.088],
    ],
    18,
  )
  const apron = type === 'engineer'
  const long = type === 'herbalist'
  const mounted = type.endsWith('cavalry')
  for (const s of sides) {
    loft(
      thighs.get(s),
      long ? linen : fabric,
      s * 0.103,
      [
        [long ? 0.47 : 0.765, 0.116, 0.145],
        [0.894, 0.121, 0.148],
        [1.03, 0.097, 0.13, 0, 0, 1],
      ],
      12,
    )
    stroke(chest, coat, [s * 0.167, 1.459, 0.084], [s * 0.08, 1.068, 0.133], 0.036)
    round(chest, gold, s * 0.144, 1.388, 0.13, 0.029, 0.031, 0.023)
  }
  for (const s of [-1, 0, 1]) {
    surface(chest, s ? gold : apron ? leather : cloth, 8, 6, (u, v) => {
      const w = (apron ? 0.15 : 0.106) + 0.022 * v
      const x = s ? s * (w + 0.01 * (u - 0.5)) : w * (2 * u - 1)
      return [
        x,
        1.075 + 0.372 * v,
        0.159 + 0.034 * Math.sin(Math.PI * v) - 1.26 * x * x + (s ? 0.004 : 0),
        1,
        0.42 * (1 - v) ** 4,
      ]
    })
  }
  // A diamond badge echoes the field colors even at oblique angles.
  round(chest, gold, 0, 1.308, 0.196, 0.068, 0.086, 0.018, 4)
  round(chest, coat, 0, 1.308, 0.208, 0.045, 0.059, 0.014, 4)
  round(chest, linen, 0, 1.308, 0.218, 0.013, 0.022, 0.009, 6)
  band(hips, leather, 0, 1.036, 0, 0.197, 0.1, 0.168)
  band(hips, gold, 0, 1.076, 0, 0.199, 0.012, 0.17)
  r.block(hips, gold, 0, 1.035, 0.17, 0.09, 0.058, 0.023)
  for (const s of sides) round(hips, leather, s * 0.175, 0.96, 0.062, 0.059, 0.073, 0.078)
  for (const edge of [false, true]) {
    surface(mantle, edge ? gold : cloth, 18, 7, (u, v) => {
      const t = edge ? 0.037 + 0.037 * v : v
      const x = 2 * u - 1,
        hem = 1 - t
      return [
        x * (0.207 + 0.083 * hem),
        1.474 - length * hem + 0.058 * x * x * hem,
        -0.153 - (mounted ? 0.39 : 0.176) * hem + 0.02 * Math.cos(13 * x) + 0.03 * x * x - (edge ? 0.004 : 0),
        0.82 + 0.15 * Math.sin(13 * x),
        t * t,
      ]
    })
  }
  band(chest, cloth, 0, 1.481, 0, 0.212, 0.083, 0.193)
  band(chest, gold, 0, 1.455, 0, 0.215, 0.012, 0.196)
}

function limbs(r, parts, s, coat, fabric) {
  const { joint, loft, round, band } = r
  const x = s * 0.115
  const thigh = joint('Thigh' + s, parts.hips, x, 0.94)
  parts.thighs.set(s, thigh)
  const calf = joint('Knee' + s, thigh, x, 0.533)
  const boot = joint('Foot' + s, calf, x, 0.118)
  loft(
    thigh,
    dark,
    x,
    [
      [0.46, 0.072, 0.068],
      [0.71, 0.094, 0.092],
      [0.949, 0.108, 0.105],
    ],
    12,
  )
  loft(
    calf,
    leather,
    x,
    [
      [0.117, 0.069, 0.067],
      [0.29, 0.065, 0.069],
      [0.461, 0.09, 0.097],
      [0.543, 0.081, 0.08],
    ],
    12,
  )
  round(calf, coat, x, 0.515, 0.047, 0.091, 0.1, 0.084)
  band(calf, gold, x, 0.429, 0, 0.092, 0.024, 0.099)
  round(boot, leather, x, 0.096, 0.067, 0.086, 0.096, 0.175, 12)
  band(boot, dark, x, 0.025, 0.068, 0.082, 0.042, 0.156)
  round(boot, coat, x, 0.077, 0.169, 0.082, 0.06, 0.086)
  const a = 0.298 * s
  const upper = joint('Arm' + s, parts.chest, 0.252 * s, 1.433)
  const lower = joint('Elbow' + s, upper, a, 1.122, -0.018)
  const hand = joint('Hand' + s, lower, a, 0.875, 0.058)
  round(upper, fabric, a, 1.266, 0, 0.086, 0.215, 0.091, 12)
  loft(
    upper,
    coat,
    a,
    [
      [1.286, 0.098, 0.118],
      [1.319, 0.11, 0.119],
      [1.443, 0.112, 0.118, 0, -s * 0.033],
      [1.5, 0.065, 0.081, 0, -s * 0.04],
      [1.51, 0, 0, 0, -s * 0.05],
    ],
    12,
  )
  band(upper, gold, a, 1.309, 0, 0.111, 0.02, 0.122)
  round(lower, leather, a, 1.12, -0.015, 0.08, 0.083, 0.082)
  loft(
    lower,
    coat,
    a,
    [
      [0.865, 0.055, 0.058, 0.06],
      [0.94, 0.069, 0.067, 0.04],
      [1.077, 0.082, 0.083, -0.004],
    ],
    12,
  )
  band(lower, gold, a, 1.035, 0.009, 0.083, 0.023, 0.086)
  band(lower, leather, a, 0.903, 0.05, 0.066, 0.046, 0.067)
  round(hand, leather, a, 0.823, 0.079, 0.062, 0.089, 0.066)
  round(hand, leather, a - s * 0.039, 0.843, 0.122, 0.03, 0.045, 0.032)
  parts.hands.set(s, hand)
}

export function person(r, type, parent = null) {
  const hips = r.joint('Hips', parent, 0, 0.94)
  const chest = r.joint('Chest', hips, 0, 1.045)
  const head = r.joint('Head', chest, 0, 1.54)
  const mantle = r.joint('Mantle', chest, 0, 1.42, -0.155)
  const parts = { hips, chest, head, mantle, thighs: new Map(), hands: new Map() }
  const [fabric, coat, cap, length] = costume[type]
  for (const s of sides) limbs(r, parts, s, coat, fabric)
  face(r, head, type, fabric, coat, cap)
  dress(r, parts, type, fabric, coat, length)
  equipment(r, parts, type)
}
