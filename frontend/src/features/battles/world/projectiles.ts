import { impactParticles } from './particles'
import type { Entity, Pose } from './frame'
import type { Miniatures } from './miniatures'
import timing from './shotTiming.json'

const { release, impact } = timing
type Kind = 'arrow' | 'bolt' | 'shot' | 'ball' | 'stone'
interface Profile {
  kind: Kind
  x: number
  y: number
  z: number
  arc: number
}

// Coordinates in the figure's local space at the release pose. The replay
// supplies the destination, including the empty hex of a recorded miss.
const profiles = new Map<string, Profile>([
  ['ranger', { kind: 'arrow', x: -0.05, y: 1.14, z: 0.43, arc: 0.58 }],
  ['crossbowman', { kind: 'bolt', x: -0.08, y: 1.11, z: 0.61, arc: 0.29 }],
  ['gunner', { kind: 'shot', x: -0.08, y: 1.12, z: 0.94, arc: 0.09 }],
  ['cannon', { kind: 'ball', x: 0, y: 0.91, z: 0.8, arc: 0.46 }],
  ['catapult', { kind: 'stone', x: 0, y: 1.46, z: 0.27, arc: 1.52 }],
  ['castle', { kind: 'arrow', x: 0, y: 1.98, z: 0.48, arc: 0.39 }],
  ['defense_tower', { kind: 'arrow', x: 0, y: 1.97, z: 0.553, arc: 0.39 }],
])
const generic = { kind: 'bolt', x: 0, y: 0.94, z: 0.28, arc: 0.34 } as const

function profile({ type, range }: Entity) {
  return profiles.get(type === 'watchtower' ? 'defense_tower' : type) ?? ((range ?? 1) > 1 ? generic : undefined)
}

export function impactTime(entity: Entity) {
  return profile(entity) ? impact : timing.melee
}

export function flight(pose: Pose, t: number, height: Miniatures['height']) {
  const start = profile(pose.entity)
  const end = pose.target
  if (!start || !end || t < release || t >= impact) return
  const p = (t - release) / (impact - release)
  const length = Math.hypot(end.x - pose.x, end.z - pose.z)
  const run = length - start.z
  const delta =
    (pose.entity.attackOutcome === 'miss' ? 0.06 : 0.78) + height(end.x, end.z) - height(pose.x, pose.z) - start.y
  const arc = start.arc * Math.min(1, length / 3)
  return {
    kind: start.kind,
    x: start.x * (1 - p),
    y: start.y + delta * p + 4 * arc * p * (1 - p),
    z: start.z + run * p,
    pitch: -Math.atan2(delta + 4 * arc * (1 - 2 * p), run),
  }
}

function burst(m: Miniatures, start: Profile, t: number) {
  const { x, y, z, kind } = start
  const p = (t - release) / 0.42
  const size = kind === 'ball' ? 0.2 : 0.103
  if (p < 0.36) {
    const r = (0.36 - p) * 3 * size
    m.put('spark', '#ff9c32', [x, y, z + r], [r, r, 2.1 * r])
    m.put('spark', '#fff7bf', [x, y, z + r], [r * 0.76, r * 1.39, r * 0.79])
  }
  if (p >= 1) return
  const r = size * (0.46 + p) * Math.sin(Math.PI * p)
  for (const side of [-1, 1]) {
    m.put('smoke', '#e7dcc5', [x + side * p * size, y + p * (0.38 + side * 0.1), z + 0.12 + p * 0.16], [r, r, r])
  }
}

function drawFlight(m: Miniatures, pose: Pose, color: string, t: number, start: Profile) {
  m.at(pose.x, pose.z, pose.yaw)
  if (start.kind === 'shot' || start.kind === 'ball') burst(m, start, t)
  const shot = flight(pose, t, m.height)!
  const { kind, x, y, z, pitch } = shot
  if (kind === 'arrow' || kind === 'bolt') {
    const length = kind === 'arrow' ? 0.49 : 0.34
    const dy = (-Math.sin(pitch) * length) / 2
    const dz = (Math.cos(pitch) * length) / 2
    m.put('box', '#f8d285', [x, y, z], [0.033, 0.033, length], pitch)
    m.put('cone', '#e0eff4', [x, y + dy, z + dz], [0.058, 0.136, 0.058], Math.PI / 2 + pitch)
    m.put('gem', color, [x, y - dy, z - dz], [0.044, 0.067, 0.118], pitch)
  } else if (kind === 'shot') {
    m.put('spark', '#ffdf84', [x, y, z], [0.055, 0.055, 0.199], pitch)
  } else {
    const r = kind === 'stone' ? 0.173 : 0.123
    m.put('stone', kind === 'stone' ? '#827878' : '#273041', [x, y, z], [r, r, r], 6 * t)
  }
}

function resultMarker(m: Miniatures, miss: boolean) {
  const y = miss ? 0.35 : 1.48
  for (const sign of [-1, 1]) {
    m.put(
      'box',
      miss ? '#e1effc' : '#ffb52d',
      [miss ? 0 : sign * 0.13, y, 0],
      [0.066, 0.42, 0.074],
      0,
      sign * (miss ? 0.78 : -0.5),
    )
    if (!miss) m.put('gem', '#fff4a1', [sign * 0.32, y + 0.12, 0.12], [0.071, 0.106, 0.061])
  }
}

export function drawAttack(m: Miniatures, pose: Pose, color: string, t: number) {
  const { entity, target } = pose
  if (!target || t < release) return
  const start = profile(entity)
  if (start && t < impact) {
    drawFlight(m, pose, color, t, start)
    return
  }
  const contact = start ? impact : timing.melee
  if (t < contact || !entity.attackOutcome) return
  const miss = entity.attackOutcome === 'miss'
  if (!miss && t < 1) {
    // Offset the burst from the target facade, including on its last frame.
    const unitRadius = start ? 0.12 : 0.33
    const radius = pose.targetBuilding ? 0.73 : unitRadius
    m.at(target.x - radius * Math.sin(pose.yaw), target.z - radius * Math.cos(pose.yaw))
    impactParticles(m, (t - contact) / (1 - contact), start?.kind === 'stone' || start?.kind === 'ball')
    // Leave the contact pose unobscured. Settled frames retain the result marker.
    if (!start) return
  }
  m.at(target.x, target.z)
  resultMarker(m, miss)
}
