import { rig, steel, rim, iron, dark, gold, leather, mail, cloth, sides } from '../units/rig.mjs'

const { joint, joints, points, surface, loft, round, band, finish } = rig()
const hips = joint('Hips', null, 0, 0.94)
const chest = joint('Chest', hips, 0, 1.045)
const head = joint('Head', chest, 0, 1.54)
const mantle = joint('Mantle', chest, 0, 1.42, -0.155)

function helmet() {
  loft(
    head,
    mail,
    0,
    [
      [1.46, 0.19, 0.16],
      [1.54, 0.13, 0.119],
      [1.625, 0.116, 0.102],
    ],
    24,
  )
  loft(
    head,
    dark,
    0,
    [
      [1.565, 0.095, 0.11, 0.011],
      [1.69, 0.133, 0.127, 0.016],
      [1.738, 0.105, 0.109, 0.016],
    ],
    22,
  )
  loft(
    head,
    steel,
    0,
    [
      [1.686, 0.142, 0.159],
      [1.716, 0.144, 0.156],
      [1.779, 0.12, 0.133],
      [1.813, 0.08, 0.095],
      [1.835, 0.043, 0.055],
      [1.84, 0, 0],
    ],
    28,
    (p, a, v) => {
      p[1] -= 0.105 * (1 - v) ** 2 * Math.max(0, -Math.cos(a))
    },
  )
  // The dark gap between the brow and the ridged visor is the eye slit.
  loft(
    head,
    gold,
    0,
    [
      [1.683, 0.144, 0.164],
      [1.69, 0.147, 0.165],
      [1.702, 0.146, 0.161],
    ],
    28,
    (p, a) => {
      p[1] -= 0.104 * Math.max(0, -Math.cos(a))
    },
  )
  loft(
    head,
    steel,
    0,
    [
      [1.521, 0.063, 0.085, 0.032],
      [1.544, 0.112, 0.126, 0.019],
      [1.624, 0.139, 0.16, 0.008],
      [1.662, 0.142, 0.154],
    ],
    24,
    (p, a, v) => {
      p[2] += 0.051 * Math.max(0, 1 - Math.abs(a) * 1.4)
      p[1] += 0.06 * (1 - v) * Math.max(0, -Math.cos(a))
    },
  )
  loft(
    head,
    gold,
    0,
    [
      [1.542, 0.006, 0.009, 0.19],
      [1.625, 0.012, 0.009, 0.217],
      [1.702, 0.013, 0.011, 0.16],
      [1.77, 0.01, 0.009, 0.143],
      [1.8, 0.008, 0.008, 0.111],
      [1.83, 0.005, 0.006, 0.062],
    ],
    8,
  )
  for (const side of sides) {
    round(head, gold, side * 0.139, 1.669, 0, 0.014, 0.024, 0.024)
    round(head, iron, side * 0.15, 1.669, 0, 0.007, 0.013, 0.013)
    for (const i of [1, 2, 3]) {
      const x = i * 0.024
      round(head, dark, x * side, 1.607, 0.216 - i * 0.022, 0.006, 0.023, 0.008, 6)
    }
  }
  band(head, gold, 0, 1.832, 0, 0.038, 0.05, 0.043)
  // Swept crest. Strands taper towards the back of the helm.
  for (let i = -2; i <= 2; i++) {
    const offset = i * 0.014
    surface(head, cloth, 7, 14, (u, t) => {
      const a = u * Math.PI * 2
      const r = (0.015 + 0.022 * Math.sin(t * Math.PI)) * (1 - t ** 5)
      return [
        offset * (1 + t) + Math.sin(a) * r,
        1.84 + 0.157 * Math.sin(t * 3.65) + r * Math.cos(a) * t - Math.abs(offset),
        0.025 - 0.35 * t ** 1.45 + r * Math.cos(a),
        0.62 + 0.38 * Math.cos(i + t * 4) ** 2,
      ]
    })
  }
}

function torso() {
  loft(
    chest,
    mail,
    0,
    [
      [0.93, 0.181, 0.14, 0, 0, 1],
      [1.12, 0.167, 0.124],
      [1.4, 0.247, 0.147],
      [1.49, 0.208, 0.12],
    ],
    22,
  )
  loft(
    chest,
    steel,
    0,
    [
      [1.02, 0.173, 0.135, 0, 0, 0.85],
      [1.14, 0.175, 0.142],
      [1.33, 0.239, 0.181, 0.014],
      [1.411, 0.245, 0.173, 0.01],
      [1.47, 0.21, 0.136],
      [1.51, 0.117, 0.103],
    ],
    24,
  )
  for (let i = 0; i < 3; i++) {
    band(chest, iron, 0, 1.11 + 0.042 * i, 0.004, 0.182 + i * 0.013, 0.053, 0.147 + i * 0.008)
    band(chest, rim, 0, 1.127 + 0.042 * i, 0.004, 0.185 + i * 0.013, 0.009, 0.15 + i * 0.008)
  }
  band(chest, iron, 0, 1.49, 0, 0.167, 0.052, 0.148)
  band(chest, gold, 0, 1.513, 0, 0.169, 0.011, 0.149)
  // Tabard and separate embroidered edges follow the breastplate.
  for (const side of [0, -1, 1]) {
    surface(chest, side ? gold : cloth, 10, 6, (u, v, j) => {
      const w = 0.102 + 0.015 * v
      const x = side ? side * (w + (u - 0.5) * 0.012) : w * (u * 2 - 1)
      const z = [0.159, 0.184, 0.187, 0.204, 0.194, 0.168, 0.124][j]
      return [
        x,
        [1.059, 1.205, 1.27, 1.33, 1.397, 1.445, 1.491][j],
        z - 1.4 * x * x + (side ? 0.003 : 0),
        1,
        j ? 0 : 0.15,
      ]
    })
  }
  // Four-point sun heraldry on the tabard.
  for (let i = 0; i < 8; i++) {
    const a = (i * Math.PI) / 4
    surface(chest, gold, 2, 3, (u, v) => {
      const l = v * (i % 2 ? 0.049 : 0.085)
      const w = (u - 0.5) * 0.036 * (1 - v)
      const x = l * Math.sin(a) + w * Math.cos(a)
      const y = l * Math.cos(a) - w * Math.sin(a)
      return [x, 1.334 + y, 0.21 - 0.21 * Math.abs(y) - 1.5 * x * x]
    })
  }
  round(chest, rim, 0, 1.334, 0.211, 0.02, 0.021, 0.008)
  band(hips, leather, 0, 1.043, 0, 0.197, 0.076, 0.173)
  band(hips, gold, 0, 1.072, 0, 0.198, 0.008, 0.174)
  round(hips, gold, 0, 1.04, 0.177, 0.049, 0.037, 0.015)
  round(hips, iron, 0, 1.04, 0.189, 0.034, 0.022, 0.009)
  loft(
    hips,
    mail,
    0,
    [
      [0.857, 0.212, 0.139],
      [0.957, 0.195, 0.133],
      [1.06, 0.171, 0.126],
    ],
    20,
  )
  // A split tunic leaves room for the thigh plates to articulate.
  for (const s of sides) {
    const leg = joints.find(b => b.name === 'Thigh' + s)
    surface(leg, cloth, 10, 8, (u, v) => {
      const x = 0.083 * s + (u - 0.5) * 0.163
      return [
        x,
        0.776 + 0.236 * v + 0.04 * Math.abs(x),
        0.197 - 0.038 * v - 1.4 * x * x,
        0.85 + 0.15 * Math.sin(u * 6),
        v ** 2,
      ]
    })
  }
  for (const side of sides) {
    round(chest, gold, side * 0.155, 1.437, 0.133, 0.039, 0.039, 0.025)
    round(chest, iron, side * 0.155, 1.437, 0.155, 0.024, 0.024, 0.009)
    round(hips, leather, side * 0.191, 0.98, 0.066, 0.046, 0.076, 0.058)
  }
  // Fabric is weighted progressively from the shoulders to the free hem.
  for (const trim of [false, true]) {
    surface(mantle, trim ? gold : cloth, 24, 10, (u, v) => {
      const t = trim ? 0.04 + 0.025 * v : v
      const x = 2 * u - 1,
        hem = 1 - t
      const fold = Math.sin(x * 15 + t) * 0.023 + Math.sin(x * 8) * 0.018
      return [
        x * (0.186 + 0.096 * hem),
        1.488 - hem * (0.82 - 0.07 * x * x),
        -0.161 - 0.209 * hem + fold * (0.24 + hem) + 0.062 * x * x - (trim ? 0.005 : 0),
        0.76 + 0.2 * Math.cos(x * 15 + t),
        t * t,
      ]
    })
  }
}

function sword(hand, x) {
  const prop = joint('Sword', hand, x, 0.818, 0.079)
  const { y, z } = points.get(prop)
  band(prop, leather, x, y, z, 0.026, 0.292, 0.026)
  round(prop, gold, x, y - 0.146, z, 0.046, 0.047, 0.036)
  round(prop, cloth, x, y - 0.146, z + 0.029, 0.026, 0.025, 0.012)
  for (const side of sides) {
    loft(
      prop,
      gold,
      x,
      [
        [y + 0.091, 0.019, 0.022, z, side * 0.156],
        [y + 0.12, 0.047, 0.028, z, side * 0.129],
        [y + 0.137, 0.087, 0.031, z, side * 0.083],
        [y + 0.16, 0.049, 0.028, z, side * 0.045],
      ],
      8,
    )
    // Separate facets keep the silver silhouette legible from either side.
    const widths = [0.055, 0.054, 0.036, 0.029, 0]
    const heights = [0.138, 0.231, 0.749, 0.824, 0.95]
    const profile = [
      [-1, 0],
      [-0.77, 0.012],
      [0, 0.024],
      [0.77, 0.012],
      [1, 0],
    ]
    const tints = [rim, '#a8c4df', '#eff8ff', rim]
    tints.forEach((tint, i) => {
      surface(prop, tint, 1, 4, (u, v, row) => {
        const [w, d] = profile[i + u]
        return [x + side * w * widths[row], y + heights[row], z + side * d * (1 - v ** 6)]
      })
    })
    round(prop, gold, x, y + 0.142, z + side * 0.022, 0.052, 0.057, 0.023)
    round(prop, cloth, x, y + 0.142, z + side * 0.044, 0.029, 0.031, 0.012)
  }
}

function shield(hand, x) {
  const prop = joint('Shield', hand, x, 0.818, 0.079)
  const { y, z } = points.get(prop)
  band(prop, leather, x, y, z, 0.028, 0.24, 0.028)
  for (const side of sides) round(prop, iron, x, y + side * 0.104, z + 0.062, 0.027, 0.023, 0.085)

  // Scale the same curved outline for the backing, raised rim and painted field.
  const outline = [
    [0, 0.37],
    [0.15, 0.35],
    [0.294, 0.31],
    [0.29, 0.085],
    [0.265, -0.07],
    [0.21, -0.2],
    [0.12, -0.325],
    [0, -0.422],
  ]
  const border = [
    ...outline,
    ...outline
      .slice(0, -1)
      .reverse()
      .map(([u, v]) => [-u, v]),
  ]
  const face = (u, v, depth) => [x + u, y + v, z + depth - 0.67 * u * u]
  function ring(tint, inner, outer, from, to) {
    surface(prop, tint, border.length - 1, 8, (u, v) => {
      const [a, b] = border[Math.round(u * (border.length - 1))]
      const r = inner + (outer - inner) * v
      return face(a * r, b * r, from + (to - from) * v)
    })
  }
  ring(leather, 1, 0, 0.116, 0.116)
  ring(iron, 1, 1, 0.116, 0.152)
  ring(gold, 0.94, 1, 0.165, 0.152)
  ring(iron, 0.87, 0.94, 0.159, 0.165)
  ring(gold, 0.845, 0.87, 0.153, 0.159)
  ring(cloth, 0, 0.845, 0.153, 0.153)
  for (const [a, b] of border.slice(0, -1)) {
    round(prop, gold, ...face(0.905 * a, 0.905 * b, 0.164), 0.011, 0.011, 0.01, 6)
  }
  // Echo the tabard's sun motif in relief.
  for (let i = 0; i < 8; i++) {
    const a = (i * Math.PI) / 4
    surface(prop, gold, 2, 5, (u, v) => {
      const r = v * (i % 2 ? 0.152 : 0.222)
      const w = (u - 0.5) * 0.115 * (1 - v)
      return face(
        r * Math.sin(a) + w * Math.cos(a),
        r * Math.cos(a) - w * Math.sin(a),
        0.161 + (1 - v) * Math.sin(u * Math.PI) * 0.035,
      )
    })
  }
  round(prop, gold, x, y, z + 0.184, 0.069, 0.069, 0.029, 12)
  round(prop, steel, x, y, z + 0.202, 0.05, 0.05, 0.027, 12)
}

function arm(s) {
  const x = s * 0.298
  const upper = joint('Arm' + s, chest, 0.252 * s, 1.433)
  const lower = joint('Elbow' + s, upper, x, 1.122, -0.018)
  const hand = joint('Hand' + s, lower, x, 0.875, 0.058)
  loft(
    upper,
    mail,
    x,
    [
      [1.095, 0.068, 0.065, -0.016],
      [1.22, 0.08, 0.083, -0.019],
      [1.389, 0.098, 0.105, 0, -s * 0.026],
    ],
    16,
  )
  for (const i of [0, 1, 2]) {
    const y = 1.253 + i * 0.065
    const r = 0.095 + 0.013 * i
    const center = x - s * 0.014 * i
    loft(
      upper,
      i === 2 ? steel : iron,
      center,
      [
        [y, r, 0.117],
        [y + 0.02, r + 0.005, 0.124],
        [y + 0.089, r - 0.01, 0.105],
        [y + 0.142, 0.04, 0.046],
        [y + 0.15, 0, 0],
      ],
      18,
      (p, a, v) => {
        p[1] += 0.028 * Math.cos(a) ** 2 * (1 - v)
      },
    )
    band(upper, i === 2 ? gold : rim, center, y + 0.017, 0, r + 0.007, 0.021, 0.124)
    round(upper, gold, center + s * (r + 0.003), y + 0.042, 0, 0.01, 0.011, 0.011, 6)
  }
  band(upper, leather, x, 1.178, -0.018, 0.081, 0.041, 0.086)
  round(lower, iron, x, 1.122, -0.017, 0.086, 0.082, 0.084, 12)
  round(lower, steel, x + 0.058 * s, 1.122, -0.034, 0.044, 0.067, 0.072)
  loft(
    lower,
    steel,
    x,
    [
      [0.863, 0.052, 0.053, 0.064],
      [0.935, 0.062, 0.062, 0.041],
      [1.056, 0.085, 0.083],
      [1.104, 0.074, 0.07, -0.015],
    ],
    14,
  )
  band(lower, gold, x, 1.055, 0, 0.087, 0.019, 0.085)
  band(lower, iron, x, 0.921, 0.047, 0.068, 0.042, 0.065)
  round(hand, leather, x, 0.823, 0.079, 0.057, 0.086, 0.062)
  for (const i of [0, 1, 2, 3]) {
    round(hand, iron, x, 0.789, 0.041 + i * 0.027, 0.055, 0.041, 0.019, 6)
  }
  round(hand, leather, x - s * 0.037, 0.828, 0.113, 0.033, 0.037, 0.043)
  round(hand, steel, x + s * 0.04, 0.832, 0.074, 0.025, 0.053, 0.066)
  if (s === -1) sword(hand, x)
  else shield(hand, x)
}

function leg(s) {
  const x = 0.115 * s
  const thigh = joint('Thigh' + s, hips, x, 0.94)
  const calf = joint('Knee' + s, thigh, x, 0.533)
  const foot = joint('Foot' + s, calf, x, 0.118)
  loft(
    thigh,
    dark,
    x,
    [
      [0.48, 0.071, 0.071],
      [0.64, 0.078, 0.086],
      [0.887, 0.111, 0.116],
      [0.946, 0.107, 0.109],
    ],
    14,
  )
  loft(
    thigh,
    steel,
    x,
    [
      [0.574, 0.085, 0.09],
      [0.619, 0.091, 0.096],
      [0.787, 0.118, 0.13],
      [0.86, 0.11, 0.124],
    ],
    14,
  )
  band(thigh, leather, x, 0.672, 0, 0.105, 0.033, 0.113)
  band(thigh, gold, x, 0.69, 0, 0.106, 0.01, 0.115)
  round(calf, iron, x, 0.531, 0.01, 0.098, 0.099, 0.104, 12)
  round(calf, steel, x, 0.531, 0.079, 0.09, 0.085, 0.055, 12)
  round(calf, gold, x + s * 0.088, 0.538, 0.035, 0.016, 0.022, 0.023)
  loft(
    calf,
    steel,
    x,
    [
      [0.146, 0.058, 0.061],
      [0.217, 0.064, 0.072],
      [0.37, 0.085, 0.09, -0.009],
      [0.479, 0.081, 0.085],
    ],
    14,
    (p, a) => {
      p[2] += 0.022 * Math.max(0, 1 - Math.abs(a) * 2)
    },
  )
  for (const y of [0.185, 0.433]) {
    const r = y < 0.4 ? 0.069 : 0.092
    band(calf, leather, x, y, 0, r, 0.034, r + 0.008)
    round(calf, gold, x + s * r, y, 0, 0.012, 0.014, 0.018)
  }
  loft(
    foot,
    leather,
    x,
    [
      [0.004, 0.077, 0.142, 0.059],
      [0.032, 0.086, 0.165, 0.069],
      [0.075, 0.085, 0.157, 0.066],
      [0.127, 0.073, 0.086, 0.008],
      [0.177, 0.067, 0.071],
    ],
    14,
  )
  band(foot, dark, x, 0.023, 0.07, 0.089, 0.036, 0.169)
  for (const i of [0, 1, 2]) {
    round(foot, i === 1 ? iron : steel, x, 0.068 + i * 0.017, 0.184 - i * 0.044, 0.081, 0.037, 0.055, 10)
  }
}

export function vanguard() {
  helmet()
  for (const s of sides) {
    arm(s)
    leg(s)
  }
  torso()
  return finish('Vanguard')
}
