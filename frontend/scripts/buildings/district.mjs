import { cloth, gold, iron, sides, steel } from '../units/rig.mjs'
import { deep, honey, light, oak, pine, shade, slate, stone } from './shop.mjs'

const terra = ['#8e402f', '#b65234', '#c96c48', '#b45838']
const moss = ['#275651', '#488779', '#326659']
const flax = ['#b07636', '#d39b48', '#d8b363']

export function barracks(b) {
  b.house(0, -0.079, 1.308, 0.918, 1.127, terra, 0.527)
  b.door(0, 0.156, 0.382, 0.337, 0.643)
  for (const s of sides) {
    b.window(s * 0.463, 0.588, 0.391, 0.159, 0.206)
    b.box(oak, s * 0.302, 0.622, 0.395, 0.059, 0.869, 0.059)
    b.box(cloth, s * 0.304, 0.721, 0.434, 0.164, 0.332, 0.036)
    b.oval(gold, s * 0.304, 0.709, 0.478, 0.097, 0.119, 0.034, 6)
    b.oval(iron, s * 0.304, 0.721, 0.501, 0.071, 0.084, 0.024, 6)
    b.fence(s * 0.479, 0.539, 0.341)
  }
  b.chimney(-0.447, -0.251, 1.762)
  b.banner(0.23, 1.684, -0.079, 0.779)
}

export function range(b) {
  b.house(0, -0.347, 1.094, 0.522, 0.872, moss, 0.331)
  for (const s of sides) {
    const x = 0.323 * s
    for (const a of sides) b.stroke(oak, [x + a * 0.158, 0.163, 0.381], [x, 0.874, 0.154], 0.041)
    b.stroke(pine, [x, 0.163, -0.063], [x, 0.804, 0.171], 0.044)
    const rings = [oak, light, '#b53134', light, '#b53134', honey]
    rings.forEach((t, i) => b.disk(t, x, 0.694, 0.177 + 0.023 * i, 0.279 - 0.046 * i, i ? 0.027 : 0.082))
    b.fence(s * 0.328, -0.034, 0.514)
  }
  b.banner(-0.417, 1.214, -0.348, 0.746)
}

export function stables(b) {
  const { box, oval, stroke } = b
  box(oak, 0, 0.593, -0.442, 1.213, 0.876, 0.084)
  for (const s of [-1, 0, 1]) {
    box(pine, s * 0.609, 0.601, -0.107, 0.078, 0.901, 0.792)
    box(oak, s * 0.609, 0.653, 0.293, 0.088, 1, 0.091)
  }
  box(cloth, 0, 1.024, 0.303, 1.295, 0.226, 0.061)
  for (const s of sides) {
    stroke(oak, [s * 0.655, 0.27, -0.396], [s * 0.655, 1.013, 0.226], 0.038, 0.038, 4)
    box(cloth, s * 0.655, 0.916, -0.087, 0.034, 0.162, 0.729)
    box(oak, s * 0.61, 0.688, -0.463, 0.083, 0.861, 0.083)
  }
  for (const s of sides) {
    const x = s * 0.292,
      hide = s === 1 ? '#a45534' : '#66545a'
    for (let i = -1; i <= 1; i++) box(pine, x, 0.268 + 0.121 * i, 0.296, 0.524, 0.108, 0.059)
    stroke(hide, [x, 0.339, 0.114], [x, 0.774, 0.223], 0.139, 0.096)
    stroke(hide, [x, 0.746, 0.221], [x, 0.606, 0.444], 0.122, 0.081, 10)
    for (const a of sides) {
      stroke(hide, [x + a * 0.055, 0.76, 0.215], [x + a * 0.103, 0.893, 0.24], 0.049, 0, 6)
      oval(deep, x + a * 0.101, 0.711, 0.314, 0.022, 0.02, 0.021)
    }
    oval(deep, x, 0.602, 0.441, 0.074, 0.053, 0.063)
    stroke(light, [x, 0.789, 0.302], [x, 0.652, 0.45], 0.031, 0.016, 5)
    box(oak, x, 0.46, 0.299, 0.566, 0.082, 0.094)
  }
  b.roof(0, 1.149, -0.091, 1.484, 1.109, 0.387, flax)
  for (const x of [-0.289, 0.246]) {
    b.column('#cb8d3e', x, 0.527, 0.164, 0.366, 0.152)
    b.column(flax[2], x, 0.527, 0.218, 0.286, 0.16)
  }
  b.fence(0, 0.669, 0.872)
  b.banner(-0.369, 1.571, -0.09, 0.691)
}

export function workshop(b) {
  const { box, stroke, disk } = b
  b.house(-0.187, -0.061, 0.808, 0.956, 1.017, undefined, 0.413)
  b.chimney(-0.387, -0.253, 1.727)
  b.chimney(-0.126, -0.246, 1.613)
  box(shade, 0.414, 0.441, -0.187, 0.421, 0.623, 0.669)
  box(slate, 0.414, 0.736, -0.186, 0.481, 0.088, 0.731)
  b.door(-0.18, 0.156, 0.414, 0.377, 0.53)
  box(deep, -0.18, 0.387, 0.544, 0.345, 0.319, 0.082)
  box('#f27333', -0.18, 0.349, 0.597, 0.294, 0.188, 0.027)
  box(honey, -0.18, 0.334, 0.61, 0.225, 0.122, 0.03)
  for (let i = 0; i < 5; i++) box(iron, -0.324 + i * 0.072, 0.376, 0.633, 0.022, 0.307, 0.032)
  // A brass wheel, with a dark inset for contrast at distance.
  for (let i = 0; i < 10; i++) {
    const a = (i * Math.PI) / 5
    stroke(
      steel,
      [0.387, 0.573, 0.324],
      [0.387 + 0.355 * Math.cos(a), 0.573 + 0.355 * Math.sin(a), 0.324],
      0.071,
      0.056,
      4,
    )
  }
  disk(gold, 0.387, 0.573, 0.336, 0.318, 0.127)
  disk(iron, 0.387, 0.573, 0.397, 0.25, 0.037)
  for (let i = 0; i < 6; i++) {
    const a = (i * Math.PI) / 3
    stroke(gold, [0.387, 0.573, 0.432], [0.387 + 0.258 * Math.cos(a), 0.573 + 0.258 * Math.sin(a), 0.432], 0.032)
  }
  disk(steel, 0.387, 0.573, 0.452, 0.089, 0.075)
  box(cloth, 0.424, 0.528, -0.527, 0.361, 0.388, 0.047)
  b.banner(0.067, 1.471, -0.062, 0.627)
}

export function infirmary(b) {
  const { box, oval } = b
  b.house(0, -0.048, 1.129, 0.856, 0.974, moss, 0.506)
  b.door(0, 0.146, 0.38, 0.282, 0.532)
  box(light, 0, 1.063, 0.381, 0.388, 0.617, 0.263)
  b.roof(0, 1.375, 0.379, 0.494, 0.431, 0.276, moss)
  b.disk('#21564d', 0, 1.079, 0.522, 0.185, 0.066)
  for (const s of sides) {
    b.window(s * 0.397, 0.609, 0.38, 0.14, 0.231)
    box(pine, s * 0.392, 0.305, 0.491, 0.331, 0.216, 0.177)
    for (let i = -1; i <= 1; i++) {
      const x = s * 0.397 + i * 0.097
      oval('#547443', x, 0.428, 0.517, 0.079, 0.097, 0.071)
      oval(i ? honey : light, x, 0.521, 0.551, 0.041, 0.044, 0.037)
    }
    b.stroke('#a6e39b', [0, 0.969, 0.561], [s * 0.119, 1.138, 0.561], 0.067, 0.009, 6)
  }
  b.stroke(light, [0, 0.939, 0.593], [0, 1.211, 0.592], 0.018)
  b.banner(0, 1.657, 0.366, 0.722)
}

export function mine(b) {
  const { box, oval, stroke } = b
  for (const s of sides) {
    for (let i = 0; i < 3; i++) {
      oval(i % 2 ? stone : shade, s * (0.49 - 0.097 * i), 0.347 + i * 0.217, -0.156, 0.326, 0.391, 0.469, 7)
    }
    box(oak, s * 0.332, 0.543, 0.324, 0.118, 0.806, 0.133)
    box(iron, s * 0.333, 0.322, 0.325, 0.139, 0.077, 0.152)
    stroke(pine, [s * 0.272, 0.58, 0.431], [s * 0.099, 0.882, 0.43], 0.049, 0.049, 4)
    box(iron, s * 0.123, 0.204, 0.527, 0.034, 0.039, 0.588)
  }
  box(deep, 0, 0.537, 0.303, 0.599, 0.777, 0.045)
  box(pine, 0, 0.914, 0.337, 0.922, 0.113, 0.201)
  box(cloth, 0, 1.012, 0.367, 0.859, 0.118, 0.141)
  b.roof(0, 1.079, -0.03, 1.117, 1.137, 0.396, terra)
  for (let i = 0; i < 4; i++) box(oak, 0, 0.17, 0.379 + i * 0.139, 0.41, 0.051, 0.059)
  box(oak, 0.457, 0.336, 0.462, 0.358, 0.242, 0.294)
  for (const s of sides) b.disk(iron, 0.46 + 0.118 * s, 0.229, 0.618, 0.085, 0.051)
  for (let i = 0; i < 9; i++) {
    const x = 0.447 + 0.1 * ((i % 3) - 1),
      z = 0.456 + 0.093 * (Math.floor(i / 3) - 1)
    oval(i % 2 ? '#ffe774' : gold, x, 0.478 + 0.025 * Math.sin(i * 6), z, 0.066, 0.078, 0.068, 5)
  }
  b.banner(-0.245, 1.493, -0.03, 0.692)
}
