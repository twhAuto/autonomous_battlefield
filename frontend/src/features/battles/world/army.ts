// Original low-poly pieces. Width and depth are radii for round primitives.
import type { BattleMap, BattleState } from '../api/battles'
import { unknownFactionColor } from '../presentation/factions'
import { miniature } from './figures'
import { point, type Pose } from './frame'
import type { Miniatures } from './miniatures'
import type { Lighting } from './settings'
import type { UnitLayer } from './models'

const ink = '#202537'
const gold = '#ffc655'
const stone = '#cabea9'

function fort(m: Miniatures, color: string, type: string) {
  const castle = type === 'castle'
  const h = castle ? 1.35 : .89
  m.put('box', stone, 0, h / 2, 0, 1.04, h, .91)
  m.put('box', '#897f7a', 0, .19, 0, 1.12, .22, .99)
  m.put('box', color, 0, h - .1, 0, 1.08, .15, .95)
  m.put('roof', ink, 0, h + .26, 0, .97, .65, .85)
  m.put('roof', color, 0, h + .35, 0, .88, .54, .78)
  for (const side of [-1, 1]) {
    m.put('box', '#563a31', 0, .37, side * .47, .32, .63, .11)
    m.put('box', ink, side * .53, h * .62, 0, .03, .26, .16)
    m.put('box', gold, side * .55, h * .62, 0, .02, .19, .085)
    if (!castle) continue
    for (const front of [-1, 1]) {
      const x = side * .51
      const z = front * .43
      m.put('hex', '#e5dac0', x, .74, z, .236, 1.28, .236)
      m.put('hex', '#828899', x, 1.32, z, .264, .15, .264)
      m.put('cone', color, x, 1.63, z, .29, .58, .29)
      m.put('box', ink, x, 1.04, z + front * .221, .068, .19, .04)
    }
  }
  if (type === 'economy') {
    m.put('box', '#7e563d', .29, 1.49, -.19, .15, .56, .16)
    m.put('gem', gold, -.36, .36, .52, .19, .18, .18)
    return
  }
  m.put('disc', '#5f4930', 0, h + .65, 0, .035, .96, .035)
  m.put('box', color, .24, h + .97, 0, .48, .27, .05, -.24)
  if (castle) {
    m.put('box', gold, .57, h + .97, 0, .18, .27, .05, -.24)
    m.put('box', gold, 0, h + .05, 0, 1.14, .06, 1.03)
  }
  m.put('gem', gold, 0, h + 1.16, 0, .075, .085, .075)
}

function figure(m: Miniatures, pose: Pose, color: string, first: boolean, progress: number, models: UnitLayer, tick: number) {
  const building = 'income' in pose.entity
  const swing = pose.target ? Math.sin(progress * Math.PI) : 0
  const lunge = !building && pose.entity.range === 1 ? .28 * swing : 0
  const x = pose.x + Math.sin(pose.yaw) * lunge
  const z = pose.z + Math.cos(pose.yaw) * lunge
  if (building) {
    m.at(x, z)
    m.put('box', '#857863', 0, -.04, 0, 1.12, .29, .99)
    fort(m, color, pose.entity.type)
  } else {
    const motion = pose.target ? 'Combat' : pose.gait ?? 'Idle'
    const phase = motion === 'Idle' ? ((tick + 3 + progress) % 4) / 4 : progress
    if (models.place(pose.entity.type, x, m.height(x, z), z, pose.yaw, color, motion, phase)) return
    m.at(x, z, pose.yaw, 0, -.115)
    miniature(m, pose.entity.type, color, first, pose.stride, swing, .024 * Math.sin(progress * Math.PI))
  }
}

function action(m: Miniatures, pose: Pose, color: string, t: number) {
  const { entity, target } = pose
  if (!target) return
  const miss = entity.attackOutcome === 'miss'
  const flight = Math.min(1, t / .72)
  if ((entity.range ?? 1) > 1) {
    m.at(pose.x, pose.z, pose.yaw)
    const length = Math.hypot(target.x - pose.x, target.z - pose.z)
    const start = 'income' in entity ? 1.55 : .95
    const end = .76 + m.height(target.x, target.z) - m.height(pose.x, pose.z)
    // A still frame keeps a dotted arc connecting the two pieces.
    for (let i = 1; i <= 16; i++) {
      const p = i / 16
      if (p > flight) break
      const radius = flight - p < .13 ? .08 : .036
      m.put('gem', color, 0, start + (end - start) * p + 3.6 * p * (1 - p), length * p, radius, radius, radius * 2)
    }
  }
  if (flight < .77 || !entity.attackOutcome) return
  m.at(target.x, target.z)
  const y = miss ? .35 : 1.48
  for (const sign of [-1, 1]) {
    m.put('box', miss ? '#e1effc' : '#ffb52d', miss ? 0 : sign * .13, y, 0, .066, .42, .074, 0, sign * (miss ? .78 : -.5))
    if (!miss) m.put('gem', '#fff4a1', sign * .32, y + .12, .12, .071, .106, .061)
  }
}

// At overview scale a single ellipse per figure replaces the moving shadow
// pass. Align it with the sunlight and the local slope of the meadow.
function distantShade(m: Miniatures, pose: Pose, sun: Lighting) {
  const [dx, dy, dz] = sun.direction
  const building = 'income' in pose.entity
  const scale = (building ? .72 : .48) / dy
  const x = pose.x - dx * scale
  const z = pose.z - dz * scale
  const yaw = Math.atan2(-dx, -dz)
  const u = Math.cos(yaw) * .5
  const v = Math.sin(yaw) * .5
  const pitch = Math.atan(m.height(x - v, z - u) - m.height(x + v, z + u))
  const roll = Math.atan(m.height(x + u, z - v) - m.height(x - u, z + v))
  m.at(x, z, yaw, 0, .045)
  m.put('shade', '#211f26', 0, 0, 0, building ? .68 : .36, 1, .32 + scale * Math.hypot(dx, dz), pitch, roll)
}

export function drawPieces(m: Miniatures, models: UnitLayer, poses: Pose[], state: BattleState, colors: Map<string, string>, t: number, distantSun?: Lighting) {
  m.clear()
  const first = colors.keys().next().value
  for (const pose of poses) {
    if (distantSun) distantShade(m, pose, distantSun)
    const color = colors.get(pose.entity.factionId) ?? unknownFactionColor
    figure(m, pose, color, pose.entity.factionId === first, t, models, state.tick)
    action(m, pose, color, t)
  }
  for (const death of state.unitDeaths ?? []) {
    const { x, z } = point(death.position)
    m.at(x, z)
    for (const sign of [-1, 1]) m.put('box', '#ffded4', 0, .12, 0, .11, .08, .78, 0, 0, sign * .785)
    if (t < 1) {
      const yaw = death.factionId === first ? Math.PI / 2 : -Math.PI / 2
      const color = colors.get(death.factionId) ?? unknownFactionColor
      if (models.place(death.type, x, m.height(x, z), z, yaw, color, 'Death', t)) continue
      m.at(x, z, -yaw, Math.min(1, t * 1.4))
      miniature(m, death.type, color, death.factionId === first)
    }
  }
  m.commit()
}

export function drawDeposits(m: Miniatures, map: BattleMap, state: BattleState) {
  m.clear()
  const depleted = state.goldMines?.filter(mine => !mine.remaining) ?? []
  map.rows.forEach((row, y) => [...row].forEach((symbol, x) => {
    if (symbol !== 'g' || depleted.some(mine => mine.position.x === x && mine.position.y === y)) return
    const center = point({ x, y })
    m.at(center.x, center.z)
    m.put('gem', '#ffb720', -.16, .25, .06, .23, .35, .26, 0, .36)
    m.put('gem', '#ffe055', .14, .29, -.15, .21, .48, .18, .21, -.34)
    m.put('gem', '#ffc632', .24, .14, .19, .18, .19, .16)
  }))
  m.commit()
}
