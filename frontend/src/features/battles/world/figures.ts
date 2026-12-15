// Instanced silhouettes for the overview and for individual assets still loading.
import timing from './shotTiming.json'
import type { Miniatures } from './miniatures'

const ink = '#202537'
const gold = '#ffc655'
const steel = '#b8cbd0'
const wood = '#875135'
const green = '#407c52'
const costumes = new Map([
  ['vanguard', steel], ['pikeman', steel], ['striker', '#be7950'], ['ranger', '#28534b'],
  ['herbalist', '#e9dcbd'], ['scout', '#357b81'], ['engineer', '#955233'],
  ['crossbowman', '#44547a'], ['gunner', '#762f41'],
])

// Keep the same silhouette and handedness when switching levels of detail.
function vanguardGear(m: Miniatures, color: string, y: number, z: number, stride: number, swing: number) {
  const front = z - stride * .14
  m.put('hex', gold, [.305, y, front + .16], [.292, .1, .31], Math.PI / 2)
  m.put('hex', color, [.305, y, front + .217], [.249, .05, .271], Math.PI / 2)
  m.put('gem', gold, [.305, y, front + .26], [.082, .082, .057])

  const pitch = .55 + swing * 1.29
  const roll = .46 - .83 * swing
  const dx = -Math.sin(roll)
  const dy = Math.cos(roll) * Math.cos(pitch)
  const dz = Math.cos(roll) * Math.sin(pitch)
  const blade = (d: number, shape: 'box' | 'gem', tint: string, w: number, h: number, depth: number) => {
    m.put(shape, tint, [-.29 + dx*d, y + dy*d, z + stride*.14 + dz*d], [w, h, depth], pitch, roll)
  }
  blade(.115, 'box', gold, .286, .06, .084)
  blade(.386, 'box', steel, .084, .51, .055)
  blade(.636, 'gem', '#e2f3ff', .052, .12, .034)
}

function rangedPose(type: string, attack?: number) {
  const ranger = type === 'ranger'
  if (attack === undefined || !(ranger || type === 'gunner' || type === 'crossbowman')) {
    return { shooting: false, raised: 0, pull: 0, extension: 0 }
  }
  const raised = Math.min(1, attack * 4, (1-attack) * 3)
  const kick = attack >= timing.release ? Math.max(0, 1 - (attack - timing.release) * 4) : 0
  const pull = ranger && attack < timing.release ? attack / timing.release : 0
  const extension = raised * (ranger ? .48 : .235) - kick*.069
  return { shooting: true, raised, pull, extension }
}

function limbs(m: Miniatures, type: string, stride: number, swing: number, lift: number, attack?: number) {
  const reach = .19 * swing
  const armor = costumes.get(type) ?? '#827260'
  const { shooting, raised, pull, extension } = rangedPose(type, attack)
  const hand = .63 + lift + (shooting ? raised * .6 : reach)
  const front = .09 + stride * .14 + (shooting ? extension : reach*1.6)
  const handX = -.29 + raised * .21
  const grip = type === 'ranger' ? -.15 - pull * .236 : .14
  // Boots swing in opposition to the arms.
  for (const side of [-1, 1]) {
    const step = side * stride
    m.put('box', '#413635', [side * .13, .33 + Math.max(0, step) * .07, step * .1], [.155, .38, .18], -step * .58)
    m.put('box', ink, [side * .13, .2 + Math.max(0, step) * .11, step * .18 + .045], [.18, .15, .26])
    const handZ = side < 0 ? front : front + raised * grip - .28 * stride
    m.put('box', armor, [side * .28, .78 + lift + raised*.247, shooting ? handZ/2 : reach - step * .09], [.2, .242, .26 + raised*.214], shooting ? -.24*raised : swing)
    m.put('box', '#613d2a', [side < 0 ? handX : .29 - raised * .32, hand, handZ], [.145, .18, .19])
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
  const lift = .055 * Math.abs(stride) + breath
  const head = 1.09 + lift
  const pose = limbs(m, type, stride, swing, lift, attack)
  const { hand, handX, front, pull, armor, reach } = pose
  if (reaction) m.lean(reaction)
  m.put('box', color, [0, .684 + lift, 0], [.44, .49, .315])
  m.put('box', ink, [0, .562 + lift, 0], [.458, .088, .34])
  m.put('box', gold, [0, .56 + lift, .18], [.104, .09, .03])
  m.put('box', color, [0, .69 + lift, -.235], [.49, .55, .08], .24)
  m.put('stone', armor, [0, head, 0], [.34, .34, .33])
  m.put('box', ranger ? '#bd8256' : ink, [0, head - .045, .225], [.4, .266, .135])
  m.put('box', armor, [0, head + .087, .213], [.51, .095, .24])
  for (const side of [-1, 1]) {
    m.put('box', ranger ? ink : '#ffe9a4', [side * .088, head - .016, .298], [.047, .04, .025])
  }
  if (ranger) {
    m.put('cone', '#306755', [0, head + .25, -.095], [.284, .358, .31], -.6)
    m.put('box', color, [0, head - .162, .204], [.438, .107, .23])
    if (pull > .34) {
      m.put('box', gold, [handX + .031, hand, front + .113 - .236 * pull], [.027, .027, .491])
    }
    for (const side of [-1, 1]) {
      m.put('box', wood, [handX, hand + side * .218, front - .077], [.05, .5, .058], -side * .34)
      const depth = pull * .236
      m.put('box', steel, [handX, hand + side*.23, front - .15 - depth/2], [.014, Math.hypot(.46, depth), .014], side*Math.atan2(depth,.46))
    }
  } else if (vanguard) {
    m.put('box', steel, [0, head - .044, .309], [.068, .222, .054])
    m.put('box', color, [0, head + .32, -.04], [.12, .21, .36], .17)
    vanguardGear(m, color, .63 + lift + reach, .09 + reach * 1.6, stride, swing)
  } else {
    uniform(m, type, color, head, swing, pose)
  }
}

function uniform(m: Miniatures, type: string, color: string, head: number, swing: number, pose: ReturnType<typeof limbs>) {
  const { hand: y, front: z, handX } = pose
  switch (type) {
    case 'striker':
      for (const s of [-1, 1]) {
        m.put('box', steel, [s * .431, y + .21, z + .156], [.077, .63, .046], .58 + swing, -s * .48)
        m.put('box', gold, [s * .344, y + .072, z + .07], [.247, .049, .067], .58, -s * .48)
      }
      break
    case 'pikeman':
      m.put('cone', steel, [0, head + .246, 0], [.245, .269, .25])
      m.put('disc', color, [.304, y, z + .158], [.247, .068, .247], Math.PI / 2)
      m.put('disc', gold, [.304, y, z + .213], [.105, .05, .105], Math.PI / 2)
      pole(m, color, -.35, y, z, swing)
      break
    case 'herbalist':
      m.put('cone', green, [0, head + .223, -.117], [.359, .373, .343], -.46)
      m.put('hex', wood, [-.29, y + .15, z], [.028, 1.51, .028])
      m.put('gem', '#64f5ad', [-.29, y + .93, z], [.128, .196, .128])
      m.put('stone', green, [.29, y - .111, z], [.111, .128, .111])
      break
    case 'engineer':
      m.put('box', wood, [0, head - .312, -.313], [.361, .457, .223])
      for (const s of [-1, 1]) m.put('hex', gold, [s * .103, head, .301], [.096, .054, .096], Math.PI / 2)
      m.put('box', wood, [-.29, y + .131, z], [.049, .506, .054])
      m.put('box', steel, [-.29, y + .353, z], [.324, .131, .133])
      break
    case 'scout':
      m.put('gem', color, [.137, head + .363, -.137], [.069, .234, .1], -.51)
      m.put('hex', gold, [-.29, y + .052, z + .114], [.056, .385, .056], 1.28)
      break
    case 'crossbowman':
      m.put('disc', steel, [0, head + .096, 0], [.392, .067, .397])
      m.put('box', ink, [handX, y, z + .103], [.077, .068, .579])
      for (const s of [-1, 1]) m.put('box', wood, [handX + s * .166, y, z + .163], [.37, .074, .062], 0, 0, s * .519)
      break
    case 'gunner':
      m.put('disc', ink, [0, head + .073, 0], [.44, .062, .436])
      m.put('gem', color, [.254, head + .306, -.112], [.086, .235, .089], -.402)
      m.put('hex', ink, [handX, y, z + .238], [.062, .835, .062], 1.571)
      m.put('hex', gold, [handX, y, z + .599], [.076, .091, .076], 1.571)
  }
}

function pole(m: Miniatures, color: string, x: number, y: number, z: number, swing: number) {
  const tilt = .124 + swing
  const dy = Math.cos(tilt)
  const dz = Math.sin(tilt)
  m.put('hex', wood, [x, y + .285 * dy, z + .285 * dz], [.026, 1.727, .026], tilt)
  m.put('cone', steel, [x, y + 1.236 * dy, z + 1.236 * dz], [.091, .22, .079], tilt)
  m.put('box', color, [x - .142, y + .956 * dy, z + .956 * dz], [.281, .145, .039], tilt)
}

function rider(m: Miniatures, color: string, heavy: boolean, stride: number, swing: number) {
  const coat = heavy ? '#54566b' : '#a55933'
  const armor = heavy ? steel : wood
  const y = .871 + Math.abs(stride) * .052
  m.put('stone', coat, [0, y, 0], [.286, .317, .71])
  m.put('box', color, [0, y + .03, 0], [.579, heavy ? .493 : .274, .832])
  m.put('box', coat, [0, y + .219, .467], [.318, .648, .333], .481)
  m.put('box', coat, [0, y + .476, .712], [.294, .311, .528], .399)
  m.put('box', ink, [0, y + .325, .911], [.25, .151, .111], .399)
  m.put('box', ink, [0, y - .158, -.668], [.138, .552, .135], .377)
  m.put('box', armor, [0, y + .435, -.046], [.383, .489, .273])
  m.put('box', color, [0, y + .435, -.265], [.438, .508, .078], .338)
  m.put('stone', armor, [0, y + .797, -.046], [.213, .24, .195])
  m.put('disc', color, [.29, y + .428, .119], [.238, .108, .226], Math.PI / 2)
  for (const s of [-1, 1]) {
    m.put('cone', coat, [s * .099, y + .697, .592], [.052, .194, .064])
    m.put('box', ink, [s * .32, y + .039, .022], [.121, .376, .126], -.014)
    for (const end of [-1, 1]) {
      const step = s * end * stride
      m.put('box', coat, [s * .159, .507, .372 * end + .093 * step], [.13, .681, .137], -.441 * step)
      m.put('box', ink, [s * .159, .173 + .052 * Math.abs(step), .372 * end + .183 * step], [.153, .128, .164])
    }
  }
  if (heavy) {
    m.put('box', steel, [0, y + .483, .816], [.146, .204, .395], .415)
    pole(m, color, -.287, y + .386, .211, swing + .36)
  } else {
    m.put('box', steel, [-.398, y + .494, .372], [.081, .606, .057], .742 + swing, .494)
  }
}

function chassis(m: Miniatures) {
  m.put('box', wood, [0, .457, 0], [.697, .181, 1.146])
  for (const s of [-1, 1]) {
    for (const end of [-1, 1]) {
      m.put('disc', ink, [s * .424, .368, end * .373], [.25, .125, .25], 0, Math.PI / 2)
      m.put('hex', gold, [s * .491, .368, end * .373], [.11, .058, .11], 0, Math.PI / 2)
    }
  }
}

function ram(m: Miniatures, color: string, swing: number) {
  chassis(m)
  for (const s of [-1, 1]) {
    m.put('box', color, [s * .239, 1.131, 0], [.639, .129, 1.299], 0, -s * .626)
    for (const z of [-.378, .378]) m.put('box', wood, [s * .329, .737, z], [.114, .581, .115])
  }
  m.put('hex', wood, [0, .746, .063 + .213 * swing], [.128, 1.399, .128], Math.PI / 2)
  m.put('hex', steel, [0, .746, .789 + .213 * swing], [.163, .269, .163], Math.PI / 2)
}

function catapult(m: Miniatures, color: string, attack?: number) {
  chassis(m)
  for (const s of [-1, 1]) m.put('box', color, [s * .23, .713, 0], [.155, .559, .304])
  const tilt = attack === undefined ? -.641 : Math.min(1, attack / timing.release, (1-attack)*2) * 1.1 - .641
  m.put('box', wood, [0, .937, 0], [.148, 1.118, .148], tilt)
  if (attack === undefined || attack < timing.release) m.put('stone', ink, [0, .937 + .577 * Math.cos(tilt), .577 * Math.sin(tilt)], [.19, .19, .19])
}

function cannon(m: Miniatures, color: string, attack?: number) {
  chassis(m)
  m.put('box', color, [0, .659, 0], [.683, .337, .842])
  const kick = attack !== undefined && attack >= timing.release ? Math.max(0, 1-(attack-timing.release)*3) : 0
  m.put('disc', ink, [0, .864, .161 - kick * .144], [.189, 1.109, .189], 1.359)
  m.put('disc', gold, [0, .965, .648 - kick * .144], [.208, .084, .208], 1.359)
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
      m.put(first ? 'disc' : 'hex', color, [0, 1.24 + breath, 0], [.335, .08, .335])
  }
}
