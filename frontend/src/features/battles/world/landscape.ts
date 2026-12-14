import type { BattleMap } from '../api/battles'
import { point } from './frame'
import type { Miniatures } from './miniatures'

const meadow = ['#84b675', '#83ae6a', '#9cbf68', '#82aa6a', '#99bf79', '#8cb779']
const rock = ['#818895', '#a2a69e', '#697584']

// A fixed seed makes the landscape identical after switching views or restarting.
function variation(x: number, y: number) {
  const n = Math.sin(x * 125.77 + y * 97.18) * 43758.5
  return n - Math.floor(n)
}

function pine(m: Miniatures, x: number, z: number, size: number) {
  m.put('disc', '#476447', x + .08, .014, z + .06, .32 * size, .018, .29 * size)
  m.put('hex', '#705039', x, .23 * size, z, .068 * size, .46 * size, .068 * size)
  m.put('cone', '#215943', x, .57 * size, z, .34 * size, .7 * size, .34 * size)
  m.put('cone', '#307959', x, .88 * size, z, .28 * size, .68 * size, .28 * size)
  m.put('cone', '#539452', x, 1.1 * size, z, .2 * size, .55 * size, .2 * size)
}

function detail(m: Miniatures, symbol: string, v: number) {
  if (symbol === 'f') {
    pine(m, -.52, -.26, 1.05)
    pine(m, .54, -.33, .82)
    pine(m, .42, .49, .52)
  } else if (symbol === '#') {
    m.put('disc', '#526145', .08, .01, .08, .76, .018, .67)
    rock.forEach((tint, i) => m.put('stone', tint, (i - 1) * .37, .25, i === 1 ? -.25 : .15,
      .44, i === 1 ? 1 + v * .35 : .46, .48, .2, v * .4 - .2, i))
    m.put('gem', '#e0dfca', .04, 1.06 + v * .25, -.17, .32, .36, .33, .2)
  } else if (symbol === 'g') {
    m.put('hex', '#715337', 0, .02, 0, .55, .04, .55)
    for (let i = 0; i < 6; i++) {
      m.put('stone', '#917654', .52 * Math.cos(i * Math.PI / 3), .06, .52 * Math.sin(i * Math.PI / 3), .18, .15, .15)
    }
  } else {
    // Small tufts and flowers leave the center free for a miniature.
    const x = Math.cos(21 * v) * .63
    const z = Math.sin(21 * v) * .63
    m.put('gem', '#709551', x, .015, z, .16, .022, .08, 0, 0, v * 6)
    if (v < .52) {
      m.put('cone', '#5d9143', x, .08, z, .046, .2, .044, 0, -.32)
      m.put('cone', '#bdd659', x - .07, .06, z, .037, .15, .04, 0, .28)
    }
    if (v < .12) m.put('gem', '#ffe799', x + .06, .135, z, .046, .035, .046)
  }
}

export function landscape(m: Miniatures, map: BattleMap) {
  const width = (map.width + .5) * Math.sqrt(3)
  const depth = map.height * 1.5 + .5
  m.at(0, 0)
  m.put('box', '#225668', 0, -1.2, 0, width * 12, .4, depth * 12)
  // Bands of light on the water around the raised board.
  for (let i = 0; i < 680; i++) {
    const x = variation(i, 17) * (width + 34) - 17
    const z = variation(31, i) * (depth + 32) - 16
    if (x > 0 && x < width - 2 && z > 0 && z < depth - 2) continue
    m.put('box', i % 4 === 0 ? '#59969a' : '#32697b', x, -.99, z, .3 + variation(i, i), .025, .07)
  }

  map.rows.forEach((row, y) => [...row].forEach((symbol, x) => {
    const center = point({ x, y })
    const v = variation(x + 1, y + 1)
    const tint = symbol === 'f' ? '#739b53' : symbol === 'g' ? '#c29c54' : meadow[Math.floor(v * meadow.length)]
    m.at(center.x, center.z)
    if (!x || !y || x === map.width - 1 || y === map.height - 1) {
      m.put('hex', '#459398', 0, -.975, 0, 1.18, .04, 1.18)
      m.put('hex', '#91c2aa', 0, -.94, 0, 1.07, .04, 1.07)
    }
    m.put('hex', '#775944', 0, -.56, 0, 1, .92, 1)
    m.put('hex', '#977448', 0, -.27, 0, 1.001, .28, 1.001)
    m.put('hex', '#6a8e49', 0, -.085, 0, 1, .125, 1)
    m.put('hex', tint, 0, -.037, 0, .986, .074, .986)
    detail(m, symbol, v)
  }))
  m.commit()
}
