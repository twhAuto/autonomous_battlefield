// Original low-poly pieces. Width and depth are radii for round primitives.
import type { BattleMap, BattleState } from '../api/battles'
import { unknownFactionColor } from '../presentation/factions'
import { drawAttack } from './projectiles'
import { showBuilding, showRuins, type Sites, type AnimationTime } from './construction'
import { trail } from './particles'
import { miniature } from './figures'
import { point, type Pose } from './frame'
import type { Miniatures } from './miniatures'
import type { Lighting } from './settings'
import type { ModelLayer } from './models'
import timing from './shotTiming.json'

// Match the lightweight gesture to the authored clip's contact and recovery.
function attackWeight(t: number) {
  if (t < 0.34) return -0.54 * Math.sin(((t / 0.34) * Math.PI) / 2)
  if (t < timing.melee) {
    const p = (t - 0.34) / (timing.melee - 0.34)
    return -0.54 + 1.54 * p * p * (3 - 2 * p)
  }
  const recovery = Math.max(0, (t - timing.melee - 0.065) / (1 - timing.melee - 0.065))
  return 1 - recovery * recovery * (3 - 2 * recovery)
}

function figure(m: Miniatures, pose: Pose, color: string, first: boolean, models: ModelLayer, time: AnimationTime) {
  // The frame sampler is the only source of world-space movement. Both
  // representations act around this pivot, including during melee contact.
  const { x, z } = pose
  const { tick, progress } = time
  if ('income' in pose.entity) {
    showBuilding(m, models, pose.entity, pose, color, time)
  } else {
    trail(m, pose, progress)
    const motion = pose.target ? 'Combat' : (pose.gait ?? 'Idle')
    const gaitPhase = pose.target ? progress : (pose.gaitPhase ?? progress)
    const phase = motion === 'Idle' ? ((tick + 3 + progress) % 4) / 4 : gaitPhase
    if (models.place(pose.entity.type, [x, m.height(x, z), z], pose.yaw, color, motion, phase, pose.reaction)) return
    const swing = pose.target ? attackWeight(progress) : 0
    m.at(x, z, pose.yaw, 0, -0.115)
    miniature(m, pose.entity.type, color, first, {
      stride: pose.stride,
      swing,
      breath: 0.024 * Math.sin(progress * Math.PI),
      attack: pose.target ? progress : undefined,
      reaction: pose.reaction,
    })
  }
}

// Close views use a contact shadow under the model. In overview the same
// soft patch stretches towards the shade side in place of a shadow map.
function groundShade(m: Miniatures, pose: Pose, sun?: Lighting) {
  const [dx, dy, dz] = sun?.direction ?? [0, 1, 0]
  const building = 'income' in pose.entity
  const scale = Math.min(1.1, (building ? 0.72 : 0.48) / dy)
  const x = pose.x - dx * scale
  const z = pose.z - dz * scale
  const yaw = Math.atan2(-dx, -dz)
  const u = Math.cos(yaw) * 0.5
  const v = Math.sin(yaw) * 0.5
  const pitch = Math.atan(m.height(x - v, z - u) - m.height(x + v, z + u))
  const roll = Math.atan(m.height(x + u, z - v) - m.height(x - u, z + v))
  m.at(x, z, yaw, 0, 0.045)
  const radius = building ? 1.01 : 0.49
  m.put('shade', '#211f26', [0, 0, 0], [radius, 1, radius + scale * Math.hypot(dx, dz)], pitch, roll)
}

export function drawPieces(
  m: Miniatures,
  models: ModelLayer,
  poses: Pose[],
  state: BattleState,
  colors: Map<string, string>,
  elapsed: number,
  { distantSun, sites }: { distantSun?: Lighting; sites?: Sites } = {},
) {
  const t = Math.min(1, elapsed)
  const time = { tick: state.tick, progress: t, sites }
  m.clear()
  const first = colors.keys().next().value
  for (const pose of poses) {
    groundShade(m, pose, distantSun)
    const color = colors.get(pose.entity.factionId) ?? unknownFactionColor
    figure(m, pose, color, pose.entity.factionId === first, models, time)
    drawAttack(m, pose, color, t)
  }
  if (sites) showRuins(m, models, sites, colors, state.tick, elapsed)
  for (const death of state.unitDeaths ?? []) {
    const { x, z } = point(death.position)
    m.at(x, z)
    for (const sign of [-1, 1]) m.put('box', '#ffded4', [0, 0.12, 0], [0.11, 0.08, 0.78], 0, 0, sign * 0.785)
    if (t < 1) {
      const yaw = death.factionId === first ? Math.PI / 2 : -Math.PI / 2
      const color = colors.get(death.factionId) ?? unknownFactionColor
      if (models.place(death.type, [x, m.height(x, z), z], yaw, color, 'Death', t)) continue
      m.at(x, z, -yaw, Math.min(1, t * 1.4))
      miniature(m, death.type, color, death.factionId === first)
    }
  }
  m.commit()
}

export function drawDeposits(m: Miniatures, map: BattleMap, state: BattleState) {
  m.clear()
  const depleted = state.goldMines?.filter(mine => !mine.remaining) ?? []
  map.rows.forEach((row, y) =>
    [...row].forEach((symbol, x) => {
      if (symbol !== 'g' || depleted.some(mine => mine.position.x === x && mine.position.y === y)) return
      const center = point({ x, y })
      m.at(center.x, center.z)
      m.put('gem', '#ffb720', [-0.16, 0.25, 0.06], [0.23, 0.35, 0.26], 0, 0.36)
      m.put('gem', '#ffe055', [0.14, 0.29, -0.15], [0.21, 0.48, 0.18], 0.21, -0.34)
      m.put('gem', '#ffc632', [0.24, 0.14, 0.19], [0.18, 0.19, 0.16])
    }),
  )
  m.commit()
}
