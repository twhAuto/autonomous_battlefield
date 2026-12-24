// Shapes are authored in world units. +Z faces the doorway. The center of
// each foundation sits on the terrain at the center of the recorded hex.
import { rig, cloth, gold, sides } from '../units/rig.mjs'

export const stone = '#c8b59b',
  light = '#f2dbb4',
  shade = '#87776b',
  slate = '#394559'
export const pine = '#ae7243',
  oak = '#603c30',
  deep = '#291f27',
  honey = '#ffb957'
export const tile = ['#354155', '#53647a', '#485970', '#647287']

export function shop() {
  const r = rig()
  const stroke = (...args) => r.stroke(null, ...args)
  const oval = (...args) => r.round(null, ...args)
  const panel = (color, sample, columns = 1, rows = 1) => r.surface(null, color, columns, rows, sample)
  // Keep cap normals independent of the tower faces and roof courses.
  function column(color, x, z, bottom, top, radius, end = radius, n = 16) {
    const ring = (u, y, r) => [x + r * Math.sin(u * 2 * Math.PI), y, z + r * Math.cos(u * 2 * Math.PI)]
    panel(color, (u, v) => ring(u, v ? top : bottom, v ? end : radius), n)
    panel(color, (u, v) => ring(u, bottom, radius * v), n)
    if (end) panel(color, (u, v) => ring(u, top, end * (1 - v)), n)
  }

  function masonry(x, z, radius, bottom, top, count) {
    const palette = [stone, '#bca991', '#d0c1a6', '#cbb9a2', '#d1bfa8']
    const rows = Math.ceil((top - bottom) / 0.153)
    const step = (top - bottom) / rows
    column(shade, x, z, bottom, top, radius - 0.014, radius - 0.014, count * 2)
    for (let row = 0; row < rows; row++) {
      for (let i = 0; i < count; i++) {
        panel(
          palette[(i * 3 + row * 7) % palette.length],
          (u, v) => {
            const a = ((i + (row % 2) / 2 + 0.019 + 0.962 * u) * Math.PI * 2) / count
            return [x + radius * Math.sin(a), bottom + step * (row + 0.024 + 0.952 * v), z + radius * Math.cos(a)]
          },
          2,
        )
      }
    }
  }
  const disk = (color, x, y, z, radius, depth) =>
    stroke(color, [x, y, z - depth / 2], [x, y, z + depth / 2], radius, radius, 16)

  function box(color, x, y, z, w, h, d) {
    for (const s of sides) {
      panel(color, (u, v) => [x + (s * w) / 2, y + (v - 0.5) * h, z - s * (u - 0.5) * d])
      panel(color, (u, v) => [x + (u - 0.5) * w, y + (s * h) / 2, z - s * (v - 0.5) * d])
      panel(color, (u, v) => [x + s * (u - 0.5) * w, y + (v - 0.5) * h, z + (s * d) / 2])
    }
  }

  function banner(x, y, z, size = 1) {
    column(oak, x, z, y, y + size * 0.635, 0.02)
    oval(gold, x, y + size * 0.652, z, 0.043, 0.055, 0.043)
    for (const edge of [false, true]) {
      panel(
        edge ? gold : cloth,
        (u, v) => {
          const t = edge ? v * 0.069 : v
          return [
            x + u * size * 0.472,
            y + size * (0.335 + 0.258 * t + 0.038 * Math.sin(u * 4) + 0.062 * u),
            z + size * 0.065 * Math.sin(7 * u) + (edge ? 0.004 : 0),
            1,
            0,
            [-0.026 * u, 0.043 * u * Math.cos(5 * u), -0.118 * size * u * Math.sin(7 * u)],
          ]
        },
        12,
        2,
      )
    }
  }

  function door(x, y, z, width, height) {
    const rad = width / 2,
      top = y + height - rad
    for (const [material, extra, offset] of [
      [light, 0.055, 0],
      [deep, 0.023, 0.015],
      [oak, 0, 0.027],
    ]) {
      box(material, x, (y + top) / 2, z + offset, width + 2 * extra, top - y, 0.055)
      disk(material, x, top, z + offset, rad + extra, 0.056)
    }
    for (let i = -2; i <= 2; i++) {
      const dx = (width * i) / 5
      const h = top - y + Math.sqrt(rad * rad - dx * dx)
      box(pine, x + dx, y + h / 2, z + 0.059, 0.012, h, 0.009)
    }
    for (const t of [0.22, 0.68]) box(deep, x, y + height * t, z + 0.07, width, 0.037, 0.018)
    oval(gold, x + width * 0.237, y + height * 0.442, z + 0.092, 0.026, 0.026, 0.022)
  }

  function window(x, y, z, w = 0.144, h = 0.246) {
    box(oak, x, y, z, w + 0.04, h + 0.04, 0.037)
    box(honey, x, y, z, w, h, 0.048)
    box(oak, x, y, z, 0.018, h, 0.059)
    box(oak, x, y + 0.026, z, w, 0.014, 0.056)
    box(light, x, y - h / 2 - 0.015, z, w + 0.088, 0.027, 0.092)
  }

  // Overlapping courses and separate gables keep the roof legible in silhouette.
  function roof(x, y, z, w, d, h, colors = tile) {
    for (const s of sides) {
      panel(light, (u, v) => [x + s * w * 0.43, y + h * v, z + d * (u - 0.5) * (1 - v) * 0.88])
      for (let i = 0; i < 6; i++) {
        const start = i / 6,
          end = (i + 1) / 6
        const edge = t => z + s * d * 0.5 * (1 - t)
        const eave = edge(start) + s * 0.031
        panel(colors[i % colors.length], (u, v) => [
          x + w * (u - 0.5),
          y + h * (start + v / 6),
          eave + (edge(end) - eave) * v,
        ])
        box(i ? slate : oak, x, y + h * start - 0.012, eave, w, i ? 0.023 : 0.051, 0.027)
        for (let j = 0; j < 6; j++) {
          const seam = x + w * ((j + 0.34 + 0.46 * (i % 2)) / 6 - 0.5)
          stroke(slate, [seam, y + h * start, eave], [seam, y + h * end, edge(end)], 0.004, 0.004, 4)
        }
      }
      for (const a of sides) {
        const side = x + a * w * 0.487
        stroke(oak, [side, y - 0.04, z + s * d * 0.534], [side, y + h + 0.026, z], 0.055, 0.055, 4)
      }
    }
    box(oak, x, y + h, z, w + 0.08, 0.082, 0.095)
    box(gold, x, y + h + 0.047, z, w + 0.076, 0.016, 0.074)
  }

  function house(x, z, w, d, h, colors = tile, pitch = 0.461) {
    box(light, x, h / 2 + 0.08, z, w, h - 0.16, d)
    box(stone, x, 0.246, z, w + 0.033, 0.187, d + 0.037)
    for (const a of sides) {
      for (const b of sides) box(oak, x + a * w * 0.49, h / 2 + 0.084, z + b * d * 0.49, 0.093, h - 0.13, 0.091)
      box(cloth, x, h - 0.122, z + a * d * 0.505, w - 0.071, 0.151, 0.037)
      box(oak, x + a * w * 0.5, h - 0.166, z, 0.04, 0.059, d)
      box(oak, x, h - 0.202, z + a * d * 0.5, w, 0.043, 0.068)
    }
    // Timber framing carries around the back for an orbiting camera.
    for (const s of sides) {
      const side = x + (s * w) / 2
      const middle = (h + 0.07) / 2
      box(oak, side, middle, z, 0.051, 0.284, 0.14)
      box(honey, side, middle, z, 0.058, 0.234, 0.104)
      box(oak, side, middle, z, 0.066, 0.022, 0.12)
      stroke(oak, [side, 0.319, z - s * d * 0.396], [side, h - 0.21, z - s * d * 0.177], 0.037, 0.037, 4)
      window(x + s * w * 0.24, middle, z - d / 2)
    }
    box(oak, x, (h + 0.18) / 2, z - d / 2, 0.051, h - 0.18, 0.055)
    roof(x, h, z, w + 0.164, d + 0.173, pitch, colors)
  }

  function fence(x, z, width) {
    for (const y of [0.32, 0.486]) box(pine, x, y, z, width, 0.062, 0.052)
    for (const s of sides) {
      box(oak, x + (s * width) / 2, 0.371, z, 0.071, 0.496, 0.075)
      column(gold, x + (s * width) / 2, z, 0.593, 0.633, 0.06, 0.035, 4)
    }
  }

  function chimney(x, z, h) {
    for (let i = 0; i < 6; i++) box(i % 2 ? shade : stone, x, h - 0.606 + i * 0.112, z, 0.206, 0.109, 0.227)
    box(oak, x, h, z, 0.246, 0.095, 0.249)
    box(stone, x, h + 0.055, z, 0.287, 0.077, 0.295)
    box(deep, x, h + 0.096, z, 0.18, 0.01, 0.182)
  }

  // A partly buried plinth covers the small slope across each tile.
  column(shade, 0, 0, -0.23, 0.083, 0.881, 0.875, 10)
  column(stone, 0, 0, 0.066, 0.147, 0.873, 0.85, 10)
  column('#887659', 0, 0, 0.142, 0.161, 0.812, 0.815, 10)
  return {
    box,
    column,
    masonry,
    oval,
    panel,
    stroke,
    disk,
    door,
    window,
    house,
    roof,
    fence,
    banner,
    chimney,
    finish: r.finish,
  }
}
