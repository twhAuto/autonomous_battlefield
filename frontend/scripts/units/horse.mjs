import { cloth, dark, gold, iron, leather, rim, sides, steel } from './rig.mjs'

function legs(r, body, hide, heavy) {
  const { joint, round, loft, band } = r
  for (const s of sides)
    for (const front of sides) {
      const x = s * 0.178,
        z = front * 0.503,
        key = s + '_' + front
      const thigh = joint('Leg' + key, body, x, 1.05, z)
      const shin = joint('Shin' + key, thigh, x, 0.551, z)
      const hoof = joint('Hoof' + key, shin, x, 0.129, z)
      loft(
        thigh,
        hide,
        x,
        [
          [0.515, 0.07, 0.068, z],
          [0.713, 0.098, 0.103, z - front * 0.049],
          [0.992, 0.143, 0.192, z],
          [1.183, 0.11, 0.132, z],
          [1.258, 0, 0, z],
        ],
        12,
      )
      round(shin, heavy ? iron : hide, x, 0.546, z, 0.087, 0.103, 0.101)
      loft(
        shin,
        hide,
        x,
        [
          [0.115, 0.069, 0.069, z],
          [0.331, 0.05, 0.06, z - 0.025],
          [0.55, 0.071, 0.069, z],
        ],
        10,
      )
      band(shin, cloth, x, 0.437, z - 0.012, 0.073, 0.092, 0.08)
      band(shin, gold, x, 0.47, z - 0.012, 0.076, 0.019, 0.083)
      loft(
        hoof,
        dark,
        x,
        [
          [0.001, 0, 0, z],
          [0.006, 0.096, 0.113, z + 0.029],
          [0.08, 0.088, 0.099, z + 0.025],
          [0.156, 0.066, 0.069, z],
        ],
        12,
      )
    }
}

function head(r, body, hide, heavy) {
  const { joint, round, loft, stroke } = r
  const neck = joint('Neck', body, 0, 1.18, 0.48)
  loft(
    neck,
    hide,
    0,
    [
      [0.91, 0.245, 0.211, 0.507],
      [1.189, 0.253, 0.304, 0.521],
      [1.44, 0.192, 0.231, 0.629],
      [1.681, 0.152, 0.208, 0.746],
      [1.803, 0.112, 0.112, 0.792],
    ],
    16,
  )
  for (let i = 0; i < 8; i++) {
    const t = i / 7
    round(neck, dark, 0, 1.316 + 0.505 * t, 0.324 + 0.397 * t, 0.099, 0.148, 0.132)
  }
  loft(
    neck,
    hide,
    0,
    [
      [1.322, 0, 0, 1.134],
      [1.367, 0.117, 0.121, 1.131],
      [1.486, 0.123, 0.193, 1.037],
      [1.614, 0.162, 0.23, 0.944],
      [1.778, 0.156, 0.202, 0.872],
      [1.861, 0.078, 0.123, 0.824],
      [1.881, 0, 0, 0.81],
    ],
    16,
  )
  round(neck, '#3f3337', 0, 1.412, 1.158, 0.129, 0.109, 0.124, 12)
  stroke(neck, heavy ? steel : rim, [0, 1.489, 1.218], [0, 1.82, 1.047], heavy ? 0.091 : 0.038, 0.073, 6)
  for (const s of sides) {
    stroke(neck, hide, [s * 0.086, 1.774, 0.794], [s * 0.144, 2.018, 0.834], 0.074, 0, 7)
    round(neck, dark, s * 0.142, 1.666, 1.022, 0.038, 0.036, 0.044)
    round(neck, rim, s * 0.171, 1.683, 1.035, 0.008, 0.009, 0.011, 5)
    round(neck, dark, s * 0.077, 1.439, 1.25, 0.022, 0.021, 0.024, 6)
    stroke(neck, leather, [s * 0.137, 1.779, 0.817], [s * 0.133, 1.451, 1.133], 0.022)
    stroke(neck, gold, [s * 0.115, 1.473, 1.148], [0, 1.526, 1.222], 0.021)
    round(neck, gold, s * 0.138, 1.478, 1.111, 0.042, 0.049, 0.048)
    stroke(neck, leather, [s * 0.134, 1.476, 1.099], [s * 0.243, 1.387, 0.265], 0.013)
    if (heavy) {
      for (let i = 0; i < 4; i++) {
        const p = [s * (0.214 - 0.015 * i), 1.27 + i * 0.117, 0.496 + i * 0.063]
        round(neck, i % 2 ? steel : iron, ...p, 0.064, 0.132, 0.233, 12)
        round(neck, gold, p[0] + s * 0.06, p[1], p[2], 0.013, 0.019, 0.019)
      }
    }
  }
}

export function horse(r, heavy) {
  const { joint, round, loft, stroke, surface } = r
  const body = joint('Mount', null, 0, 0)
  const hide = heavy ? '#636575' : '#a65632'
  round(body, hide, 0, 1.037, 0, 0.327, 0.366, 0.817, 20)
  round(body, hide, 0, 1.088, -0.491, 0.335, 0.322, 0.363, 16)
  round(body, hide, 0, 1.088, 0.456, 0.313, 0.336, 0.346, 16)
  legs(r, body, hide, heavy)
  head(r, body, hide, heavy)
  const tail = joint('Tail', body, 0, 1.23, -0.748)
  loft(
    tail,
    dark,
    0,
    [
      [0.337, 0.027, 0.014, -1.128],
      [0.517, 0.087, 0.059, -1.04],
      [0.927, 0.091, 0.126, -0.928],
      [1.197, 0.071, 0.114, -0.802],
      [1.271, 0, 0, -0.753],
    ],
    12,
  )
  // Saddle blanket drapes over the flanks with a scalloped hem.
  const length = heavy ? 0.624 : 0.419
  for (const trim of [-1, 0, 1]) {
    surface(body, trim ? gold : cloth, 20, trim ? 1 : 20, (u, v) => {
      const t = trim ? (trim < 0 ? 0.008 : 0.978) + 0.014 * v : v
      const z = 2 * u - 1,
        a = (t - 0.5) * Math.PI
      const h = Math.cos(a)
      const w = Math.sin(a) * (0.365 + 0.043 * h + (trim ? 0.005 : 0))
      return [
        w,
        1.45 - (0.327 + length) * (1 - h) + 0.052 * z * z + 0.024 * Math.cos(z * 10) * (1 - h),
        z * (heavy ? 0.655 : 0.466) - 0.097,
        0.92 + 0.08 * Math.cos(16 * z),
      ]
    })
  }
  for (const s of sides) {
    for (const z of [-0.41, 0.316]) {
      stroke(body, leather, [s * 0.305, 1.279, z], [s * 0.393, 0.863, z], 0.037)
      round(body, gold, s * 0.391, 0.911, z, 0.021, 0.045, 0.047)
    }
    if (heavy) round(body, steel, s * 0.175, 1.119, 0.684, 0.165, 0.213, 0.123)
  }
  round(body, leather, 0, 1.37, -0.11, 0.297, 0.101, 0.371, 16)
  return body
}
