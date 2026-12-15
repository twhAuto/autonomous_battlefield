// The overview and per-asset fallbacks use the same instanced batches as units.
import type { Miniatures } from './miniatures'

const oak = '#744329'
const gold = '#f4b948'
const stone = '#c3b39f'
const tile = '#39465d'
const cream = '#ebd6ad'
const sides = [-1, 1]

const roofs = new Map([['barracks','#b95834'], ['economy','#b95834'], ['stables','#d39947'],
    ['infirmary','#347a62'], ['archery_range','#347a62']])

function flag(m: Miniatures, color: string, y: number, flutter: number) {
  m.put('hex', oak, [0, y + .209, 0], [.025, .476, .025])
  const angle = (flutter - .5) * .59
  m.put('box', color, [.196*Math.cos(angle), y + .326, -.196*Math.sin(angle)], [.392, .221, .036], 0, 0, angle)
  m.put('gem', gold, [0, y + .461, 0], [.057, .069, .057])
}

function fortification(m: Miniatures, type: string, color: string, flutter: number) {
  if (type === 'castle') {
    m.put('box', stone, [0, .634, 0], [1.236, .992, 1.109])
    m.put('box', stone, [0, 1.37, 0], [.755, .731, .714])
    m.put('roof', tile, [0, 1.862, 0], [.737, .437, .641])
    m.put('box', color, [0, 1.586, 0], [.829, .168, .771])
    for (const x of sides) for (const z of sides) {
      m.put('hex', stone, [x*.507, .718, z*.451], [.217, 1.238, .217])
      m.put('hex', color, [x*.507, 1.204, z*.451], [.239, .175, .239])
      m.put('cone', tile, [x*.507, 1.557, z*.451], [.296, .534, .296])
    }
    m.put('box', oak, [0, .515, .559], [.423, .742, .123])
    flag(m, color, 2.038, flutter)
  } else if (type === 'defense_tower') {
    m.put('disc', stone, [0, .891, 0], [.461, 1.522, .461])
    m.put('disc', color, [0, 1.443, 0], [.484, .248, .484])
    m.put('disc', cream, [0, 1.627, 0], [.529, .148, .529])
    for (let i = 0; i < 8; i++) {
      const angle = i * Math.PI / 4
      m.put('box', stone, [.431*Math.sin(angle), 1.778, .431*Math.cos(angle)], [.177, .202, .177])
    }
    flag(m, color, 1.708, flutter)
  } else {
    for (const x of sides) for (const z of sides) {
      m.put('box', oak, [x*.363, .767, z*.354], [.114, 1.326, .126])
    }
    m.put('box', color, [0, 1.219, 0], [1.038, .284, .99])
    m.put('roof', tile, [0, 1.692, 0], [.858, .444, .849])
    flag(m, color, 1.881, flutter)
  }
}

function landmark(m: Miniatures, type: string, front: number) {
  switch (type) {
    case 'infirmary':
      m.put('box', cream, [0, 1.105, front], [.382, .621, .398])
      m.put('roof', '#347a62', [0, 1.525, front], [.377, .324, .356])
      m.put('gem', '#5da85a', [0, 1.101, front + .209], [.121, .173, .039], 0, -.433)
      break
    case 'archery_range':
      for (const x of sides) {
        m.put('box', oak, [x*.31, .475, .283], [.061, .688, .061])
        m.put('disc', cream, [x*.31, .664, .345], [.252, .089, .252], Math.PI / 2)
        m.put('disc', '#b82e30', [x*.31, .664, .395], [.159, .065, .159], Math.PI / 2)
        m.put('disc', gold, [x*.31, .664, .432], [.071, .042, .071], Math.PI / 2)
      }
      break
    case 'stables':
      for (const x of sides) {
        m.put('box', '#342a24', [x*.288, .588, front], [.441, .751, .057])
        m.put('box', oak, [x*.288, .657, front + .101], [.211, .17, .329], .52)
      }
      m.put('box', oak, [0, .383, front + .211], [1.201, .132, .068])
      break
    case 'economy':
      m.put('stone', stone, [-.407, .439, front], [.331, .365, .288])
      for (const x of [.274,.415,.536]) m.put('gem', gold, [x, .361, front + .152], [.126, .208, .143])
      break
    case 'siege_workshop':
      for (const x of [-.415, -.182]) m.put('box', oak, [x, 1.329, -.18], [.198, .759, .183])
      m.put('disc', gold, [.363, .598, front + .1], [.292, .157, .292], Math.PI / 2)
      m.put('disc', tile, [.363, .598, front + .18], [.161, .088, .161], Math.PI / 2)
      break
    default:
      for (const x of sides) m.put('hex', gold, [x*.38, .655, front + .061], [.131, .081, .155], Math.PI / 2)
  }
}

export function buildingFigure(m: Miniatures, type: string, color: string, flutter = 0) {
  m.put('disc', '#857863', [0, -.037, 0], [.842, .369, .842])
  if (['castle','defense_tower','outpost'].includes(type)) {
    fortification(m, type, color, flutter)
    return
  }
  const range = type === 'archery_range'
  const z = range ? -.311 : -.084
  const depth = range ? .567 : .918
  const front = z + depth / 2
  m.put('box', cream, [0, .562, z], [1.178, .864, depth])
  m.put('box', color, [0, .907, z], [1.229, .161, depth + .071])
  for (const s of sides) m.put('box', roofs.get(type) ?? tile, [0, 1.179, z + s * depth/4], [1.387, .113, depth*.722], s*.688)
  if (!range) m.put('box', oak, [0, .488, front], [.32, .672, .109])
  landmark(m, type, front)
  flag(m, color, 1.359, flutter)
}
