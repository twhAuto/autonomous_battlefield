// Instanced silhouettes for the overview and for individual assets still loading.
import timing from './shotTiming.json'
import type { Miniatures } from './miniatures'

const ink = '#202537'
const gold = '#ffc655'
const steel = '#b8cbd0'
const wood = '#875135'
const green = '#407c52'
const costumes = new Map([
  ['vanguard', steel],
  ['pikeman', steel],
  ['striker', '#be7950'],
  ['ranger', '#28534b'],
  ['herbalist', '#e9dcbd'],
  ['scout', '#357b81'],
  ['engineer', '#955233'],
  ['crossbowman', '#44547a'],
  ['gunner', '#762f41'],
])

// Keep the same silhouette and handedness when switching levels of detail.
function vanguardGear(m: Miniatures, color: string, y: number, z: number, stride: number, swing: number) {
  const front = z - stride * 0.14
  m.put('hex', gold, [0.305, y, front + 0.16], [0.292, 0.1, 0.31], Math.PI / 2)
  m.put('hex', color, [0.305, y, front + 0.217], [0.249, 0.05, 0.271], Math.PI / 2)
  m.put('gem', gold, [0.305, y, front + 0.26], [0.082, 0.082, 0.057])

  const pitch = 0.55 + swing * 1.29
  const roll = 0.46 - 0.83 * swing
  const dx = -Math.sin(roll)
  const dy = Math.cos(roll) * Math.cos(pitch)
  const dz = Math.cos(roll) * Math.sin(pitch)
  const blade = (d: number, shape: 'box' | 'gem', tint: string, w: number, h: number, depth: number) => {
    m.put(shape, tint, [-0.29 + dx * d, y + dy * d, z + stride * 0.14 + dz * d], [w, h, depth], pitch, roll)
  }
  blade(0.115, 'box', gold, 0.286, 0.06, 0.084)
  blade(0.386, 'box', steel, 0.084, 0.51, 0.055)
  blade(0.636, 'gem', '#e2f3ff', 0.052, 0.12, 0.034)
}

function rangedPose(type: string, attack?: number) {
  const ranger = type === 'ranger'
  if (attack === undefined || !(ranger || type === 'gunner' || type === 'crossbowman')) {
    return { shooting: false, raised: 0, pull: 0, extension: 0 }
  }
  const raised = Math.min(1, attack * 4, (1 - attack) * 3)
  const kick = attack >= timing.release ? Math.max(0, 1 - (attack - timing.release) * 4) : 0
  const pull = ranger && attack < timing.release ? attack / timing.release : 0
  const extension = raised * (ranger ? 0.48 : 0.235) - kick * 0.069
  return { shooting: true, raised, pull, extension }
}

function limbs(m: Miniatures, type: string, stride: number, swing: number, lift: number, attack?: number) {
  const reach = 0.19 * swing
  const armor = costumes.get(type) ?? '#827260'
  const { shooting, raised, pull, extension } = rangedPose(type, attack)
  const hand = 0.63 + lift + (shooting ? raised * 0.6 : reach)
  const front = 0.09 + stride * 0.14 + (shooting ? extension : reach * 1.6)
  const handX = -0.29 + raised * 0.21
  const grip = type === 'ranger' ? -0.15 - pull * 0.236 : 0.14
  // Boots swing in opposition to the arms.
  for (const side of [-1, 1]) {
    const step = side * stride
    m.put(
      'box',
      '#413635',
      [side * 0.13, 0.33 + Math.max(0, step) * 0.07, step * 0.1],
      [0.155, 0.38, 0.18],
      -step * 0.58,
    )
    m.put('box', ink, [side * 0.13, 0.2 + Math.max(0, step) * 0.11, step * 0.18 + 0.045], [0.18, 0.15, 0.26])
    const handZ = side < 0 ? front : front + raised * grip - 0.28 * stride
    m.put(
      'box',
      armor,
      [side * 0.28, 0.78 + lift + raised * 0.247, shooting ? handZ / 2 : reach - step * 0.09],
      [0.2, 0.242, 0.26 + raised * 0.214],
      shooting ? -0.24 * raised : swing,
    )
    m.put('box', '#613d2a', [side < 0 ? handX : 0.29 - raised * 0.32, hand, handZ], [0.145, 0.18, 0.19])
  }
  return { hand, handX, front, pull, armor, reach }
}

interface FigureMotion {
  stride?: number
  swing?: number
  breath?: number
  attack?: number
  reaction?: number
}

function soldier(m: Miniatures, type: string, color: string, motion: FigureMotion) {
  const { stride = 0, swing = 0, breath = 0, attack, reaction } = motion
  const ranger = type === 'ranger'
  const vanguard = type === 'vanguard'
  const lift = 0.055 * Math.abs(stride) + breath
  const head = 1.09 + lift
  const pose = limbs(m, type, stride, swing, lift, attack)
  const { hand, handX, front, pull, armor, reach } = pose
  if (reaction) m.lean(reaction)
  m.put('box', color, [0, 0.684 + lift, 0], [0.44, 0.49, 0.315])
  m.put('box', ink, [0, 0.562 + lift, 0], [0.458, 0.088, 0.34])
  m.put('box', gold, [0, 0.56 + lift, 0.18], [0.104, 0.09, 0.03])
  m.put('box', color, [0, 0.69 + lift, -0.235], [0.49, 0.55, 0.08], 0.24)
  m.put('stone', armor, [0, head, 0], [0.34, 0.34, 0.33])
  m.put('box', ranger ? '#bd8256' : ink, [0, head - 0.045, 0.225], [0.4, 0.266, 0.135])
  m.put('box', armor, [0, head + 0.087, 0.213], [0.51, 0.095, 0.24])
  for (const side of [-1, 1]) {
    m.put('box', ranger ? ink : '#ffe9a4', [side * 0.088, head - 0.016, 0.298], [0.047, 0.04, 0.025])
  }
  if (ranger) {
    m.put('cone', '#306755', [0, head + 0.25, -0.095], [0.284, 0.358, 0.31], -0.6)
    m.put('box', color, [0, head - 0.162, 0.204], [0.438, 0.107, 0.23])
    if (pull > 0.34) {
      m.put('box', gold, [handX + 0.031, hand, front + 0.113 - 0.236 * pull], [0.027, 0.027, 0.491])
    }
    for (const side of [-1, 1]) {
      m.put('box', wood, [handX, hand + side * 0.218, front - 0.077], [0.05, 0.5, 0.058], -side * 0.34)
      const depth = pull * 0.236
      m.put(
        'box',
        steel,
        [handX, hand + side * 0.23, front - 0.15 - depth / 2],
        [0.014, Math.hypot(0.46, depth), 0.014],
        side * Math.atan2(depth, 0.46),
      )
    }
  } else if (vanguard) {
    m.put('box', steel, [0, head - 0.044, 0.309], [0.068, 0.222, 0.054])
    m.put('box', color, [0, head + 0.32, -0.04], [0.12, 0.21, 0.36], 0.17)
    vanguardGear(m, color, 0.63 + lift + reach, 0.09 + reach * 1.6, stride, swing)
  } else {
    uniform(m, type, color, head, swing, pose)
  }
}

function uniform(
  m: Miniatures,
  type: string,
  color: string,
  head: number,
  swing: number,
  pose: ReturnType<typeof limbs>,
) {
  const { hand: y, front: z, handX } = pose
  switch (type) {
    case 'striker':
      for (const s of [-1, 1]) {
        m.put('box', steel, [s * 0.431, y + 0.21, z + 0.156], [0.077, 0.63, 0.046], 0.58 + swing, -s * 0.48)
        m.put('box', gold, [s * 0.344, y + 0.072, z + 0.07], [0.247, 0.049, 0.067], 0.58, -s * 0.48)
      }
      break
    case 'pikeman':
      m.put('cone', steel, [0, head + 0.246, 0], [0.245, 0.269, 0.25])
      m.put('disc', color, [0.304, y, z + 0.158], [0.247, 0.068, 0.247], Math.PI / 2)
      m.put('disc', gold, [0.304, y, z + 0.213], [0.105, 0.05, 0.105], Math.PI / 2)
      pole(m, color, -0.35, y, z, swing)
      break
    case 'herbalist':
      m.put('cone', green, [0, head + 0.223, -0.117], [0.359, 0.373, 0.343], -0.46)
      m.put('hex', wood, [-0.29, y + 0.15, z], [0.028, 1.51, 0.028])
      m.put('gem', '#64f5ad', [-0.29, y + 0.93, z], [0.128, 0.196, 0.128])
      m.put('stone', green, [0.29, y - 0.111, z], [0.111, 0.128, 0.111])
      break
    case 'engineer':
      m.put('box', wood, [0, head - 0.312, -0.313], [0.361, 0.457, 0.223])
      for (const s of [-1, 1]) m.put('hex', gold, [s * 0.103, head, 0.301], [0.096, 0.054, 0.096], Math.PI / 2)
      m.put('box', wood, [-0.29, y + 0.131, z], [0.049, 0.506, 0.054])
      m.put('box', steel, [-0.29, y + 0.353, z], [0.324, 0.131, 0.133])
      break
    case 'scout':
      m.put('gem', color, [0.137, head + 0.363, -0.137], [0.069, 0.234, 0.1], -0.51)
      m.put('hex', gold, [-0.29, y + 0.052, z + 0.114], [0.056, 0.385, 0.056], 1.28)
      break
    case 'crossbowman':
      m.put('disc', steel, [0, head + 0.096, 0], [0.392, 0.067, 0.397])
      m.put('box', ink, [handX, y, z + 0.103], [0.077, 0.068, 0.579])
      for (const s of [-1, 1])
        m.put('box', wood, [handX + s * 0.166, y, z + 0.163], [0.37, 0.074, 0.062], 0, 0, s * 0.519)
      break
    case 'gunner':
      m.put('disc', ink, [0, head + 0.073, 0], [0.44, 0.062, 0.436])
      m.put('gem', color, [0.254, head + 0.306, -0.112], [0.086, 0.235, 0.089], -0.402)
      m.put('hex', ink, [handX, y, z + 0.238], [0.062, 0.835, 0.062], 1.571)
      m.put('hex', gold, [handX, y, z + 0.599], [0.076, 0.091, 0.076], 1.571)
  }
}

function pole(m: Miniatures, color: string, x: number, y: number, z: number, swing: number) {
  const tilt = 0.124 + swing
  const dy = Math.cos(tilt)
  const dz = Math.sin(tilt)
  m.put('hex', wood, [x, y + 0.285 * dy, z + 0.285 * dz], [0.026, 1.727, 0.026], tilt)
  m.put('cone', steel, [x, y + 1.236 * dy, z + 1.236 * dz], [0.091, 0.22, 0.079], tilt)
  m.put('box', color, [x - 0.142, y + 0.956 * dy, z + 0.956 * dz], [0.281, 0.145, 0.039], tilt)
}

function rider(m: Miniatures, color: string, heavy: boolean, stride: number, swing: number) {
  const coat = heavy ? '#54566b' : '#a55933'
  const armor = heavy ? steel : wood
  const y = 0.871 + Math.abs(stride) * 0.052
  m.put('stone', coat, [0, y, 0], [0.286, 0.317, 0.71])
  m.put('box', color, [0, y + 0.03, 0], [0.579, heavy ? 0.493 : 0.274, 0.832])
  m.put('box', coat, [0, y + 0.219, 0.467], [0.318, 0.648, 0.333], 0.481)
  m.put('box', coat, [0, y + 0.476, 0.712], [0.294, 0.311, 0.528], 0.399)
  m.put('box', ink, [0, y + 0.325, 0.911], [0.25, 0.151, 0.111], 0.399)
  m.put('box', ink, [0, y - 0.158, -0.668], [0.138, 0.552, 0.135], 0.377)
  m.put('box', armor, [0, y + 0.435, -0.046], [0.383, 0.489, 0.273])
  m.put('box', color, [0, y + 0.435, -0.265], [0.438, 0.508, 0.078], 0.338)
  m.put('stone', armor, [0, y + 0.797, -0.046], [0.213, 0.24, 0.195])
  m.put('disc', color, [0.29, y + 0.428, 0.119], [0.238, 0.108, 0.226], Math.PI / 2)
  for (const s of [-1, 1]) {
    m.put('cone', coat, [s * 0.099, y + 0.697, 0.592], [0.052, 0.194, 0.064])
    m.put('box', ink, [s * 0.32, y + 0.039, 0.022], [0.121, 0.376, 0.126], -0.014)
    for (const end of [-1, 1]) {
      const step = s * end * stride
      m.put('box', coat, [s * 0.159, 0.507, 0.372 * end + 0.093 * step], [0.13, 0.681, 0.137], -0.441 * step)
      m.put('box', ink, [s * 0.159, 0.173 + 0.052 * Math.abs(step), 0.372 * end + 0.183 * step], [0.153, 0.128, 0.164])
    }
  }
  if (heavy) {
    m.put('box', steel, [0, y + 0.483, 0.816], [0.146, 0.204, 0.395], 0.415)
    pole(m, color, -0.287, y + 0.386, 0.211, swing + 0.36)
  } else {
    m.put('box', steel, [-0.398, y + 0.494, 0.372], [0.081, 0.606, 0.057], 0.742 + swing, 0.494)
  }
}

function chassis(m: Miniatures) {
  m.put('box', wood, [0, 0.457, 0], [0.697, 0.181, 1.146])
  for (const s of [-1, 1]) {
    for (const end of [-1, 1]) {
      m.put('disc', ink, [s * 0.424, 0.368, end * 0.373], [0.25, 0.125, 0.25], 0, Math.PI / 2)
      m.put('hex', gold, [s * 0.491, 0.368, end * 0.373], [0.11, 0.058, 0.11], 0, Math.PI / 2)
    }
  }
}

function ram(m: Miniatures, color: string, swing: number) {
  chassis(m)
  for (const s of [-1, 1]) {
    m.put('box', color, [s * 0.239, 1.131, 0], [0.639, 0.129, 1.299], 0, -s * 0.626)
    for (const z of [-0.378, 0.378]) m.put('box', wood, [s * 0.329, 0.737, z], [0.114, 0.581, 0.115])
  }
  m.put('hex', wood, [0, 0.746, 0.063 + 0.213 * swing], [0.128, 1.399, 0.128], Math.PI / 2)
  m.put('hex', steel, [0, 0.746, 0.789 + 0.213 * swing], [0.163, 0.269, 0.163], Math.PI / 2)
}

function catapult(m: Miniatures, color: string, attack?: number) {
  chassis(m)
  for (const s of [-1, 1]) m.put('box', color, [s * 0.23, 0.713, 0], [0.155, 0.559, 0.304])
  const tilt = attack === undefined ? -0.641 : Math.min(1, attack / timing.release, (1 - attack) * 2) * 1.1 - 0.641
  m.put('box', wood, [0, 0.937, 0], [0.148, 1.118, 0.148], tilt)
  if (attack === undefined || attack < timing.release)
    m.put('stone', ink, [0, 0.937 + 0.577 * Math.cos(tilt), 0.577 * Math.sin(tilt)], [0.19, 0.19, 0.19])
}

function cannon(m: Miniatures, color: string, attack?: number) {
  chassis(m)
  m.put('box', color, [0, 0.659, 0], [0.683, 0.337, 0.842])
  const kick = attack !== undefined && attack >= timing.release ? Math.max(0, 1 - (attack - timing.release) * 3) : 0
  m.put('disc', ink, [0, 0.864, 0.161 - kick * 0.144], [0.189, 1.109, 0.189], 1.359)
  m.put('disc', gold, [0, 0.965, 0.648 - kick * 0.144], [0.208, 0.084, 0.208], 1.359)
}

export function miniature(m: Miniatures, type: string, color: string, first: boolean, motion: FigureMotion = {}) {
  const { stride = 0, swing = 0, breath = 0, attack } = motion
  switch (type) {
    case 'raider_cavalry':
    case 'heavy_cavalry':
      rider(m, color, type === 'heavy_cavalry', stride, swing)
      break
    case 'battering_ram':
      ram(m, color, swing)
      break
    case 'catapult':
      catapult(m, color, attack)
      break
    case 'cannon':
      cannon(m, color, attack)
      break
    default:
      soldier(m, type, color, motion)
      m.put(first ? 'disc' : 'hex', color, [0, 1.24 + breath, 0], [0.335, 0.08, 0.335])
  }
}
