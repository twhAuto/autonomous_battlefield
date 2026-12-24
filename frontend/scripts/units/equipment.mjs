// Costume pieces use coordinates relative to the palm. Each item has one
// joint, so it can follow the pose without bending with the sleeve.
import { cloth, gold, iron, leather, rim, sides, steel } from './rig.mjs'

const oak = '#985b35'
const jade = '#58cf91'

function inHand(r, hand, s) {
  const x = s * 0.298,
    y = 0.818,
    z = 0.079
  const bone = r.joint(s < 0 ? 'RightItem' : 'LeftItem', hand, x, y, z)
  const at = ([a, b, c]) => [x + a, y + b, z + c]
  return {
    bone,
    at,
    stroke: (tint, a, b, ...sizes) => r.stroke(bone, tint, at(a), at(b), ...sizes),
    oval: (tint, p, ...sizes) => r.round(bone, tint, ...at(p), ...sizes),
    panel: (tint, p, ...sizes) => r.block(bone, tint, ...at(p), ...sizes),
    ribbon: (tint, sample) => r.surface(bone, tint, 9, 4, (u, v) => at(sample(u, v))),
  }
}

function sabre({ stroke, oval }, s) {
  stroke(leather, [0, -0.14, 0], [0, 0.15, 0], 0.025)
  oval(gold, [0, -0.135, 0], 0.041, 0.042, 0.034)
  stroke(gold, [-0.149, 0.093, 0], [0.149, 0.136, 0], 0.034, 0.028, 5)
  stroke(steel, [0, 0.12, 0], [s * 0.025, 0.56, 0], 0.064, 0.052, 4)
  stroke(rim, [s * 0.025, 0.56, 0], [s * 0.09, 0.799, 0], 0.053, 0, 4)
  oval(gold, [0, 0.126, 0], 0.055, 0.055, 0.054)
  oval(cloth, [0, 0.126, 0.045], 0.03, 0.031, 0.024)
}

function standard({ stroke, oval, ribbon }, mounted) {
  const h = mounted ? 1.09 : 1.29
  stroke(oak, [0, -0.76, 0], [0, h, 0], 0.029, 0.025)
  for (const y of [-0.76, 0.12, h - 0.24, h]) oval(gold, [0, y, 0], 0.044, 0.042, 0.043)
  stroke(rim, [0, h, 0], [0, h + 0.264, 0], 0.084, 0, 5)
  for (const edge of [false, true])
    ribbon(edge ? gold : cloth, (u, v) => [
      -0.024 - 0.46 * u,
      h - 0.046 - 0.199 * (1 - u) * (edge ? v * 0.122 : v) - 0.074 * u,
      0.04 * Math.sin(u * 7) + (edge ? 0.006 : 0),
    ])
}

function buckler({ oval }) {
  oval(iron, [0, 0, 0.088], 0.304, 0.304, 0.064, 16)
  oval(gold, [0, 0, 0.111], 0.3, 0.3, 0.069, 16)
  oval(cloth, [0, 0, 0.137], 0.266, 0.266, 0.071, 16)
  oval(gold, [0, 0, 0.18], 0.125, 0.125, 0.083, 12)
  oval(steel, [0, 0, 0.211], 0.091, 0.091, 0.074, 12)
}

function bow(r, { stroke, oval, at, bone }, horizontal) {
  const draw = horizontal ? null : r.joint('Draw', bone, ...at([0, 0, 0]))
  if (draw) {
    const arrow = r.joint('Arrow', draw, ...at([0.046, 0, -0.23]))
    r.stroke(arrow, oak, at([0.046, 0, -0.23]), at([0.046, 0, 0.437]), 0.013)
    r.stroke(arrow, rim, at([0.046, 0, 0.405]), at([0.046, 0, 0.514]), 0.039, 0, 4)
    r.stroke(arrow, cloth, at([0.046, 0, -0.208]), at([0.046, 0, -0.111]), 0.034, 0.016, 4)
  }
  const p = (a, b) => (horizontal ? [a, 0.19 + b, -0.03] : [0, a, b])
  if (horizontal) stroke(iron, [0, -0.21, 0], [0, 0.47, 0], 0.051, 0.039, 5)
  for (const s of sides) {
    let prev = p(0, 0)
    const width = horizontal ? 0.43 : 0.64
    for (let i = 1; i <= 9; i++) {
      const t = i / 9
      const next = p(s * t * width, -0.22 * t ** 1.6 + 0.06 * t ** 8)
      stroke(i === 9 || i === 3 ? gold : oak, prev, next, 0.038 - 0.02 * t)
      prev = next
    }
    if (horizontal) stroke(rim, prev, p(0, -0.23), 0.006)
    else
      r.surface(draw, rim, 5, 1, (u, v) => {
        const a = u * 2 * Math.PI
        return [...at([0.007 * Math.cos(a), s * 0.64 * v, -0.23 + 0.07 * v + 0.007 * Math.sin(a)]), 1, v]
      })
  }
  oval(gold, p(0, 0), 0.061, 0.052, 0.045)
}

function pack(r, chest, type) {
  if (type === 'engineer') {
    r.block(chest, leather, 0, 1.27, -0.258, 0.34, 0.4, 0.21)
    for (const s of sides) r.block(chest, gold, s * 0.109, 1.27, -0.364, 0.035, 0.396, 0.012)
    r.stroke(chest, '#ddd6bb', [-0.241, 1.5, -0.25], [0.241, 1.5, -0.25], 0.085)
  } else if (type === 'ranger' || type === 'crossbowman') {
    r.stroke(chest, leather, [0.074, 1.02, -0.305], [-0.183, 1.48, -0.222], 0.085, 0.113, 12)
    r.stroke(chest, gold, [-0.158, 1.446, -0.23], [-0.183, 1.48, -0.222], 0.118)
    for (let i = 0; i < 5; i++) {
      const x = -0.28 + 0.038 * i,
        h = 1.739 - 0.031 * (i % 3)
      r.stroke(chest, oak, [x + 0.129, 1.42, -0.256], [x, h, -0.26], 0.012)
      r.stroke(chest, i % 2 ? cloth : rim, [x + 0.039, h - 0.093, -0.26], [x, h, -0.26], 0.034, 0.018, 4)
    }
  }
}

function staff({ stroke, oval }) {
  stroke(oak, [0, -0.868, 0], [0, 0.824, 0], 0.027)
  for (const s of sides) {
    stroke(jade, [0, 0.752, 0], [s * 0.174, 0.948, 0], 0.071, 0.002, 6)
    stroke(gold, [0, 0.759, 0.06], [s * 0.167, 0.94, 0.014], 0.009)
  }
  oval(gold, [0, 0.824, 0], 0.066, 0.062, 0.067)
  oval(jade, [0, 0.914, 0], 0.073, 0.117, 0.073)
}

export function equipment(r, { chest, hands }, type) {
  pack(r, chest, type)
  const right = inHand(r, hands.get(-1), -1)
  if (type === 'striker') {
    sabre(right, -1)
    sabre(inHand(r, hands.get(1), 1), 1)
  } else if (type === 'pikeman' || type === 'heavy_cavalry') {
    standard(right, type === 'heavy_cavalry')
    buckler(inHand(r, hands.get(1), 1))
  } else if (type === 'raider_cavalry') {
    sabre(right, -1)
    buckler(inHand(r, hands.get(1), 1))
  } else if (type === 'scout') {
    right.stroke(leather, [0, -0.126, 0], [0, 0.353, 0], 0.049, 0.069)
    for (const y of [-0.129, 0.174, 0.359]) right.oval(gold, [0, y, 0], 0.073, 0.03, 0.073)
    right.oval('#5cdbef', [0, 0.378, 0], 0.051, 0.022, 0.051)
    r.stroke(chest, '#efdbad', [-0.19, 1.067, -0.295], [0.19, 1.486, -0.222], 0.072)
  } else if (type === 'engineer') {
    right.stroke(oak, [0, -0.13, 0], [0, 0.403, 0], 0.029)
    right.panel(iron, [0, 0.385, 0], 0.32, 0.133, 0.115)
    for (const s of sides) right.panel(steel, [s * 0.148, 0.385, 0], 0.042, 0.149, 0.129)
    right.oval(gold, [0, 0.385, 0.06], 0.044, 0.044, 0.013)
  } else if (type === 'herbalist') {
    staff(right)
    const flask = inHand(r, hands.get(1), 1)
    flask.oval(jade, [0, -0.137, 0], 0.097, 0.107, 0.097, 12)
    flask.stroke(gold, [0, -0.058, 0], [0, 0.082, 0], 0.036)
  } else if (type === 'gunner') {
    right.stroke(leather, [0, -0.18, 0], [0, 0.325, 0], 0.079, 0.052, 5)
    right.stroke(iron, [0, 0.303, 0], [0, 0.85, 0], 0.052, 0.068)
    for (const y of [0.272, 0.435, 0.832]) right.oval(gold, [0, y, 0], 0.074, 0.033, 0.074)
  } else {
    bow(r, right, type === 'crossbowman')
  }
}
