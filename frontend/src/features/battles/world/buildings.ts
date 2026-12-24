// The overview and per-asset fallbacks use the same instanced batches as units.
import type { Miniatures } from './miniatures'

const oak = '#744329'
const gold = '#f4b948'
const stone = '#c3b39f'
const tile = '#39465d'
const cream = '#ebd6ad'
const sides = [-1, 1]

const roofs = new Map([
  ['barracks', '#b95834'],
  ['economy', '#b95834'],
  ['stables', '#d39947'],
  ['infirmary', '#347a62'],
  ['archery_range', '#347a62'],
])

function flag(m: Miniatures, color: string, y: number, flutter: number) {
  m.put('hex', oak, [0, y + 0.209, 0], [0.025, 0.476, 0.025])
  const angle = (flutter - 0.5) * 0.59
  m.put(
    'box',
    color,
    [0.196 * Math.cos(angle), y + 0.326, -0.196 * Math.sin(angle)],
    [0.392, 0.221, 0.036],
    0,
    0,
    angle,
  )
  m.put('gem', gold, [0, y + 0.461, 0], [0.057, 0.069, 0.057])
}

function fortification(m: Miniatures, type: string, color: string, flutter: number) {
  if (type === 'castle') {
    m.put('box', stone, [0, 0.634, 0], [1.236, 0.992, 1.109])
    m.put('box', stone, [0, 1.37, 0], [0.755, 0.731, 0.714])
    m.put('roof', tile, [0, 1.862, 0], [0.737, 0.437, 0.641])
    m.put('box', color, [0, 1.586, 0], [0.829, 0.168, 0.771])
    for (const x of sides)
      for (const z of sides) {
        m.put('hex', stone, [x * 0.507, 0.718, z * 0.451], [0.217, 1.238, 0.217])
        m.put('hex', color, [x * 0.507, 1.204, z * 0.451], [0.239, 0.175, 0.239])
        m.put('cone', tile, [x * 0.507, 1.557, z * 0.451], [0.296, 0.534, 0.296])
      }
    m.put('box', oak, [0, 0.515, 0.559], [0.423, 0.742, 0.123])
    flag(m, color, 2.038, flutter)
  } else if (type === 'defense_tower') {
    m.put('disc', stone, [0, 0.891, 0], [0.461, 1.522, 0.461])
    m.put('disc', color, [0, 1.443, 0], [0.484, 0.248, 0.484])
    m.put('disc', cream, [0, 1.627, 0], [0.529, 0.148, 0.529])
    for (let i = 0; i < 8; i++) {
      const angle = (i * Math.PI) / 4
      m.put('box', stone, [0.431 * Math.sin(angle), 1.778, 0.431 * Math.cos(angle)], [0.177, 0.202, 0.177])
    }
    flag(m, color, 1.708, flutter)
  } else {
    for (const x of sides)
      for (const z of sides) {
        m.put('box', oak, [x * 0.363, 0.767, z * 0.354], [0.114, 1.326, 0.126])
      }
    m.put('box', color, [0, 1.219, 0], [1.038, 0.284, 0.99])
    m.put('roof', tile, [0, 1.692, 0], [0.858, 0.444, 0.849])
    flag(m, color, 1.881, flutter)
  }
}

function landmark(m: Miniatures, type: string, front: number) {
  switch (type) {
    case 'infirmary':
      m.put('box', cream, [0, 1.105, front], [0.382, 0.621, 0.398])
      m.put('roof', '#347a62', [0, 1.525, front], [0.377, 0.324, 0.356])
      m.put('gem', '#5da85a', [0, 1.101, front + 0.209], [0.121, 0.173, 0.039], 0, -0.433)
      break
    case 'archery_range':
      for (const x of sides) {
        m.put('box', oak, [x * 0.31, 0.475, 0.283], [0.061, 0.688, 0.061])
        m.put('disc', cream, [x * 0.31, 0.664, 0.345], [0.252, 0.089, 0.252], Math.PI / 2)
        m.put('disc', '#b82e30', [x * 0.31, 0.664, 0.395], [0.159, 0.065, 0.159], Math.PI / 2)
        m.put('disc', gold, [x * 0.31, 0.664, 0.432], [0.071, 0.042, 0.071], Math.PI / 2)
      }
      break
    case 'stables':
      for (const x of sides) {
        m.put('box', '#342a24', [x * 0.288, 0.588, front], [0.441, 0.751, 0.057])
        m.put('box', oak, [x * 0.288, 0.657, front + 0.101], [0.211, 0.17, 0.329], 0.52)
      }
      m.put('box', oak, [0, 0.383, front + 0.211], [1.201, 0.132, 0.068])
      break
    case 'economy':
      m.put('stone', stone, [-0.407, 0.439, front], [0.331, 0.365, 0.288])
      for (const x of [0.274, 0.415, 0.536]) m.put('gem', gold, [x, 0.361, front + 0.152], [0.126, 0.208, 0.143])
      break
    case 'siege_workshop':
      for (const x of [-0.415, -0.182]) m.put('box', oak, [x, 1.329, -0.18], [0.198, 0.759, 0.183])
      m.put('disc', gold, [0.363, 0.598, front + 0.1], [0.292, 0.157, 0.292], Math.PI / 2)
      m.put('disc', tile, [0.363, 0.598, front + 0.18], [0.161, 0.088, 0.161], Math.PI / 2)
      break
    default:
      for (const x of sides) m.put('hex', gold, [x * 0.38, 0.655, front + 0.061], [0.131, 0.081, 0.155], Math.PI / 2)
  }
}

export function buildingFigure(m: Miniatures, type: string, color: string, flutter = 0) {
  m.put('disc', '#857863', [0, -0.037, 0], [0.842, 0.369, 0.842])
  if (['castle', 'defense_tower', 'outpost'].includes(type)) {
    fortification(m, type, color, flutter)
    return
  }
  const range = type === 'archery_range'
  const z = range ? -0.311 : -0.084
  const depth = range ? 0.567 : 0.918
  const front = z + depth / 2
  m.put('box', cream, [0, 0.562, z], [1.178, 0.864, depth])
  m.put('box', color, [0, 0.907, z], [1.229, 0.161, depth + 0.071])
  for (const s of sides)
    m.put('box', roofs.get(type) ?? tile, [0, 1.179, z + (s * depth) / 4], [1.387, 0.113, depth * 0.722], s * 0.688)
  if (!range) m.put('box', oak, [0, 0.488, front], [0.32, 0.672, 0.109])
  landmark(m, type, front)
  flag(m, color, 1.359, flutter)
}
