// Original low-poly pieces. Width and depth are radii for round primitives.
import type { BattleMap, BattleState } from '../api/battles'
import { unknownFactionColor } from '../presentation/factions'
import { drawAttack } from './projectiles'
import { showBuilding, showRuins, type Sites } from './construction'
import { trail } from './particles'
import { miniature } from './figures'
import { point, type Pose } from './frame'
import type { Miniatures } from './miniatures'
import type { Lighting } from './settings'
import type { ModelLayer } from './models'

function figure(m: Miniatures, pose: Pose, color: string, first: boolean, progress: number, models: ModelLayer, tick: number, sites?: Sites) {
  const building = 'income' in pose.entity
  const swing = pose.target ? Math.sin(progress * Math.PI) : 0
  const lunge = !building && pose.entity.range === 1 ? .28 * swing : 0
  const x = pose.x + Math.sin(pose.yaw) * lunge
  const z = pose.z + Math.cos(pose.yaw) * lunge
  if ('income' in pose.entity) {
    showBuilding(m, models, pose.entity, pose, color, tick, progress, sites)
  } else {
    trail(m, pose, progress)
    const motion = pose.target ? 'Combat' : pose.gait ?? 'Idle'
    const phase = motion === 'Idle' ? ((tick + 3 + progress) % 4) / 4 : progress
    if (models.place(pose.entity.type, x, m.height(x, z), z, pose.yaw, color, motion, phase)) return
    m.at(x, z, pose.yaw, 0, -.115)
    miniature(m, pose.entity.type, color, first, pose.stride, swing, .024 * Math.sin(progress * Math.PI), pose.target ? progress : undefined)
  }
}

// Close views use a contact shadow under the model. In overview the same
// soft patch stretches towards the shade side in place of a shadow map.
function groundShade(m: Miniatures, pose: Pose, sun?: Lighting) {
  const [dx, dy, dz] = sun?.direction ?? [0, 1, 0]
  const building = 'income' in pose.entity
  const scale = Math.min(1.1, (building ? .72 : .48) / dy)
  const x = pose.x - dx * scale
  const z = pose.z - dz * scale
  const yaw = Math.atan2(-dx, -dz)
  const u = Math.cos(yaw) * .5
  const v = Math.sin(yaw) * .5
  const pitch = Math.atan(m.height(x - v, z - u) - m.height(x + v, z + u))
  const roll = Math.atan(m.height(x + u, z - v) - m.height(x - u, z + v))
  m.at(x, z, yaw, 0, .045)
  const radius = building ? 1.01 : .49
  m.put('shade', '#211f26', 0, 0, 0, radius, 1, radius + scale * Math.hypot(dx, dz), pitch, roll)
}

export function drawPieces(m: Miniatures, models: ModelLayer, poses: Pose[], state: BattleState, colors: Map<string, string>, elapsed: number, distantSun?: Lighting, sites?: Sites) {
  const t = Math.min(1, elapsed)
  m.clear()
  const first = colors.keys().next().value
  for (const pose of poses) {
    groundShade(m, pose, distantSun)
    const color = colors.get(pose.entity.factionId) ?? unknownFactionColor
    figure(m, pose, color, pose.entity.factionId === first, t, models, state.tick, sites)
    drawAttack(m, pose, color, t)
  }
  if (sites) showRuins(m, models, sites, colors, state.tick, elapsed)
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
