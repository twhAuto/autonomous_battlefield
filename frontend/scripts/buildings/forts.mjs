import { cloth, gold, sides, steel } from '../units/rig.mjs'
import { deep, honey, light, oak, pine, shade, slate, stone, tile } from './shop.mjs'

function turret(b, x, z, radius, h, cone) {
  const { column, box } = b
  b.masonry(x, z, radius, 0.155, h, radius > 0.3 ? 13 : 8)
  column(shade, x, z, 0.122, 0.327, radius * 1.17, radius, 12)
  column(cloth, x, z, h - 0.248, h - 0.094, radius * 1.035, radius * 1.035, 24)
  column(gold, x, z, h - 0.122, h - 0.098, radius * 1.056, radius * 1.056, 24)
  column(shade, x, z, h - 0.092, h + 0.025, radius, radius * 1.172, 12)
  column(light, x, z, h + 0.024, h + 0.092, radius * 1.172, radius * 1.172, 12)
  for (const s of sides) {
    box(deep, x, h - 0.467, z + s * (radius - 0.004), 0.093, 0.242, 0.043)
    box(honey, x, h - 0.469, z + s * radius, 0.032, 0.169, 0.046)
    box(deep, x + s * (radius - 0.004), h - 0.467, z, 0.041, 0.24, 0.093)
    box(honey, x + s * radius, h - 0.469, z, 0.046, 0.17, 0.032)
  }
  if (cone) {
    for (let i = 0; i < 4; i++) {
      const r = radius * 1.325
      column(
        tile[i],
        x,
        z,
        h + 0.085 + r * 0.4 * i,
        h + 0.085 + r * 0.4 * (i + 1),
        r * (1.04 - i / 4),
        r * (0.75 - i / 4),
        12,
      )
    }
    b.oval(gold, x, h + 0.088 + radius * 2.12, z, 0.046, 0.062, 0.046)
  } else {
    for (let i = 0; i < 12; i++) {
      const a = (i * Math.PI) / 6
      box(light, x + radius * 0.98 * Math.cos(a), h + 0.169, z + radius * 0.98 * Math.sin(a), 0.153, 0.169, 0.151)
    }
  }
}

export function castle(b) {
  const { box, window, banner, column } = b
  for (const s of sides) {
    box(stone, s * 0.511, 0.538, 0, 0.193, 0.818, 1.13)
    box(stone, 0, 0.533, s * 0.494, 1.16, 0.837, 0.217)
    for (const a of sides) turret(b, s * 0.499, a * 0.457, 0.212, a === 1 ? 1.215 : 1.493, true)
    for (let i = -1; i <= 1; i++) {
      box(light, s * 0.515, 0.981, i * 0.214, 0.18, 0.176, 0.139)
      box(light, i * 0.216, 0.981, s * 0.494, 0.132, 0.176, 0.192)
    }
  }
  box(stone, 0, 1.141, -0.061, 0.768, 1.226, 0.664)
  box(shade, 0, 1.628, -0.061, 0.827, 0.112, 0.734)
  box(cloth, 0, 1.736, -0.061, 0.846, 0.112, 0.746)
  for (const x of [-0.206, 0, 0.206]) {
    window(x, 1.371, 0.277, 0.109, 0.298)
    window(x, 1.371, -0.397, 0.109, 0.298)
  }
  for (const s of sides) {
    box(cloth, s * 0.618, 0.642, 0, 0.036, 0.518, 0.261)
    b.oval(gold, s * 0.645, 0.678, 0, 0.031, 0.111, 0.089, 6)
    box(oak, s * 0.389, 1.341, -0.061, 0.043, 0.317, 0.132)
    box(honey, s * 0.397, 1.341, -0.061, 0.05, 0.261, 0.081)
  }
  b.roof(0, 1.792, -0.061, 0.946, 0.825, 0.386)
  box(shade, 0, 0.574, 0.586, 0.621, 0.841, 0.127)
  b.door(0, 0.135, 0.651, 0.398, 0.721)
  for (let i = 0; i < 3; i++) box(stone, 0, 0.134 - i * 0.042, 0.687 + i * 0.072, 0.496, 0.085, 0.165)
  for (const s of sides) {
    column(gold, s * 0.286, 0.679, 0.844, 1.115, 0.018)
    box(cloth, s * 0.24, 0.997, 0.684, 0.133, 0.277, 0.031)
    b.oval(gold, s * 0.24, 1.021, 0.708, 0.041, 0.051, 0.014, 4)
  }
  banner(0, 2.194, -0.061, 1.015)
}

export function tower(b) {
  turret(b, 0, 0, 0.443, 1.691, false)
  b.door(0, 0.141, 0.443, 0.294, 0.596)
  for (const s of sides) {
    b.box(cloth, s * 0.267, 1.195, 0.368, 0.139, 0.416, 0.032)
    b.oval(gold, s * 0.267, 1.26, 0.391, 0.045, 0.063, 0.016, 4)
  }
  b.column(slate, 0, 0, 1.783, 1.827, 0.368)
  b.banner(0, 1.807, 0, 1.082)
}

export function outpost(b) {
  const { box, stroke, column } = b
  for (const s of sides) {
    for (const a of sides) {
      box(oak, s * 0.342, 0.816, a * 0.35, 0.093, 1.349, 0.099)
      stroke(pine, [s * 0.342, 0.296, a * 0.35], [s * 0.342, 1.14, -a * 0.35], 0.063, 0.063, 4)
    }
    stroke(pine, [s * 0.342, 0.309, -0.35], [-s * 0.342, 1.14, -0.35], 0.058, 0.058, 4)
    box(oak, s * 0.156, 0.664, 0.414, 0.051, 1.089, 0.054)
    box(cloth, 0, 1.263, s * 0.468, 0.962, 0.244, 0.049)
    box(pine, s * 0.453, 1.296, 0, 0.091, 0.293, 0.961)
    box(gold, 0, 1.37, s * 0.482, 0.973, 0.03, 0.057)
    for (let i = -2; i <= 2; i++) {
      const top = 0.57 + 0.061 * Math.cos(i * 3)
      column(oak, s * 0.561, 0.176 * i, 0.124, top, 0.091, 0.077, 7)
      column(pine, s * 0.561, 0.176 * i, top, top + 0.126, 0.077, 0, 7)
    }
  }
  for (let i = 0; i < 6; i++) box(pine, 0, 0.283 + 0.146 * i, 0.425, 0.303, 0.046, 0.052)
  box(oak, 0, 1.103, 0, 1, 0.108, 1)
  box(steel, 0, 1.241, 0.498, 0.142, 0.138, 0.063)
  b.roof(0, 1.58, 0, 1.116, 1.068, 0.326)
  b.banner(-0.368, 1.94, 0, 0.737)
}
