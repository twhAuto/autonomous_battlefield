import type { BattleBuilding, BattleState, HexPosition } from '../api/battles'
import { buildingFigure } from './buildings'
import { point, type Point } from './frame'
import type { Miniatures } from './miniatures'
import type { ModelLayer } from './models'
import { dustRing } from './particles'
import { impactTime } from './projectiles'
import { buildingHeights } from './settings'
import { variation } from './terrain'

export interface BuildingPose {
  ceiling: number
  tilt: number
  flutter: number
  soot: number
}

interface Change {
  kind: 'build' | 'damage' | 'collapse'
  start: number
  previousHealth: number
}

export interface Sites {
  changes: Map<string, Change>
  ruins: BattleBuilding[]
  end: number
}

const collapseDuration = 0.86
const tile = (p: HexPosition) => p.x + ',' + p.y
const clamp = (x: number) => Math.min(1, Math.max(0, x))
const smooth = (x: number) => x * x * (3 - 2 * x)

function hitTimes(state: BattleState) {
  const impacts = new Map<string, number>()
  for (const unit of state.units ?? []) {
    if (unit.attackOutcome !== 'hit' || !unit.attackTargetPosition) continue
    const key = tile(unit.attackTargetPosition)
    impacts.set(key, Math.max(impacts.get(key) ?? 0, impactTime(unit)))
  }
  return impacts
}

function transition(b: BattleBuilding, old?: BattleBuilding, carried?: Change, hit = 0.19): Change | undefined {
  if (!old && b.health > 0 && b.type !== 'castle') return { kind: 'build', start: 0, previousHealth: 0 }
  if (old && old.health > 0 && old.health > b.health) {
    return { kind: b.health > 0 ? 'damage' : 'collapse', start: hit, previousHealth: old.health }
  }
  if (b.health <= 0 && carried?.kind === 'collapse' && carried.start >= 0) {
    return { ...carried, start: carried.start - 1 }
  }
}

// Late impacts can leave only a fraction of a tick for the collapse. Continue
// it into the next consecutive frame. A seek always starts from settled data.
export function sitesFor(state: BattleState, prior?: BattleState, previous?: Sites): Sites {
  const changes = new Map<string, Change>()
  const ruins = new Map<string, BattleBuilding>()
  const occupied = new Set<string>()
  const last = new Map(prior?.buildings?.map(b => [b.id, b]))
  const impacts = hitTimes(state)
  let end = 1
  for (const b of state.buildings ?? []) {
    const key = tile(b.position)
    const old = last.get(b.id)
    if (b.health > 0) occupied.add(key)
    else if (!ruins.has(key) || old?.health) ruins.set(key, b)
    if (!prior?.buildings) continue
    const change = transition(b, old, previous?.changes.get(b.id), impacts.get(key))
    if (!change) continue
    changes.set(b.id, change)
    if (change.kind === 'collapse') {
      end = Math.max(end, change.start + collapseDuration)
      ruins.set(key, b)
    }
  }
  for (const key of occupied) ruins.delete(key)
  return { changes, ruins: [...ruins.values()], end }
}

function scaffold(m: Miniatures, height: number, t: number) {
  const h = height * Math.min(1, t * 4.5, (1 - t) * 5)
  if (h < 0.19) return
  for (const s of [-1, 1]) {
    for (const a of [-1, 1]) {
      m.put('box', '#805338', [s * 0.68, h / 2, a * 0.613], [0.052, h, 0.052])
    }
    for (let y = 0.38; y < h; y += 0.4) {
      m.put('box', '#d09961', [0, y, s * 0.62], [1.449, 0.051, 0.116])
      m.put('box', '#97683c', [s * 0.68, y, 0], [0.086, 0.052, 1.266])
    }
  }
  dustRing(m, t, 1)
}

function damage(m: Miniatures, h: number, severity: number, time: number) {
  const base = h * 0.62
  for (let i = 0; i < 7; i++) {
    const p = (time * 0.31 + i / 7) % 1
    const size = severity * (0.148 + 0.428 * p) * Math.sin(Math.PI * p)
    m.put(
      'smoke',
      '#3e3734',
      [0.19 + 0.556 * p, base + p * 1.48, 0.189 + 0.092 * Math.sin(8 * p)],
      [size, size * 1.35, size],
    )
  }
  if (severity < 0.5) return
  for (let i = 0; i < 4; i++) {
    const flicker = Math.cos(i * 4 + time * Math.PI * 2)
    const flame = (0.291 + 0.127 * flicker) * severity
    m.put(
      'ember',
      i % 2 ? '#ffba42' : '#f47123',
      [0.134 + i * 0.081, base - 0.115 + flame / 2, 0.272],
      [0.068, flame, 0.079],
      0.15,
      0.17 * flicker,
    )
    m.put(
      'spark',
      '#ffbf53',
      [0.173 + i * 0.072, base + 0.224 + flicker * 0.145, 0.283],
      [0.014, 0.039, 0.016],
      0.09,
      -0.28,
    )
  }
}

function rubble(m: Miniatures, t: number, seed: number) {
  const lift = 4 * t * (1 - t)
  m.put('shade', '#342a29', [0, 0.036, 0], [0.79, 1, 0.79])
  for (let i = 0; i < 11; i++) {
    const a = i * 2.4
    const v = variation(i, seed)
    const d = (0.14 + 0.534 * v) * (0.45 + 0.55 * t)
    const r = (0.075 + 0.092 * v) * (0.36 + 0.64 * t)
    m.put(
      i % 3 ? 'stone' : 'box',
      i % 3 ? '#74675a' : '#553a2c',
      [d * Math.cos(a), 0.046 + lift * v * 0.84, d * Math.sin(a)],
      [r * 1.46, r * 0.64, r],
      t * a,
      v,
      t * 3,
    )
  }
  dustRing(m, t, 1.26)
}

export interface AnimationTime {
  tick: number
  progress: number
  sites?: Sites
}

export function showBuilding(
  m: Miniatures,
  models: ModelLayer,
  b: BattleBuilding,
  pos: Point,
  color: string,
  { tick, progress: t, sites }: AnimationTime,
) {
  const { x, z } = pos
  const type = b.type === 'watchtower' ? 'defense_tower' : b.type
  const h = buildingHeights.get(type) ?? 2.15
  const change = sites?.changes.get(b.id)
  const age = change ? t - change.start : 1
  const build = change?.kind === 'build' ? smooth(clamp(age)) : 1
  const fall = change?.kind === 'collapse' ? clamp(age / collapseDuration) : Number(b.health <= 0)
  const shake = change?.kind === 'damage' && age > 0 ? Math.sin(34 * age) * Math.exp(-11 * age) * 0.052 : 0
  const hp = change && (age < 0 || change.kind === 'collapse') ? change.previousHealth : b.health
  const severity = hp > 0 ? clamp(1.51 - (1.96 * hp) / b.maxHealth) : 0
  const seed = variation(x, z)
  m.at(x, z)
  if (fall > 0) rubble(m, fall, seed)
  if (fall === 1) return
  if (build < 1) scaffold(m, h * 0.87, t)
  if (severity > 0 && fall < 0.4) damage(m, h, severity * (1 - fall * 2.5), tick - 1 + t + seed)
  const motion: BuildingPose = {
    ceiling: h * (0.06 + 0.94 * build),
    tilt: shake + fall * fall * 0.41,
    flutter: 0.5 + 0.5 * Math.sin((tick - 1 + t + seed) * Math.PI * 2),
    soot: Math.max(severity, fall),
  }
  const offset = -h * smooth(fall)
  if (models.place(type, [x, m.height(x, z) + offset, z], 0, color, motion)) return
  m.at(x, z, 0, (motion.tilt * 2) / Math.PI, offset, motion.ceiling)
  buildingFigure(m, type, color, motion.flutter)
}

export function showRuins(
  m: Miniatures,
  models: ModelLayer,
  sites: Sites,
  colors: Map<string, string>,
  tick: number,
  t: number,
) {
  for (const b of sites.ruins) {
    showBuilding(m, models, b, point(b.position), colors.get(b.factionId) ?? '#938673', { tick, progress: t, sites })
  }
}
