// Everything in a pose comes from the displayed state and, during playback, its predecessor.
import type { BattleBuilding, BattleState, BattleUnit, HexPosition } from '../api/battles'
import { impactTime } from './projectiles'
import { hexCenter, hexDistance, movementRoute } from '../presentation/hex'

export type Entity = BattleBuilding | BattleUnit
export interface Point {
  x: number
  z: number
}
export interface Pose extends Point {
  entity: Entity
  stride: number
  gait?: 'Walk' | 'Run'
  gaitPhase?: number
  reaction?: number
  yaw: number
  target?: Point
  targetBuilding?: boolean
  steps?: Array<Point & { at: number }>
}
export interface WorldFrame {
  state: BattleState
  seekVersion: number
  duration: number
  final?: boolean
}

export function point(hex: HexPosition): Point {
  const { x, y } = hexCenter(hex, 1)
  return { x, z: y }
}

export function canAnimate(previous: WorldFrame | undefined, current: WorldFrame) {
  return (
    current.duration > 0 &&
    previous?.seekVersion === current.seekVersion &&
    previous.state.battleId === current.state.battleId &&
    previous.state.tick + 1 === current.state.tick
  )
}

export function living(state: BattleState): Entity[] {
  return [...(state.buildings ?? []), ...(state.units ?? [])].filter(entity => entity.health > 0)
}

function recordedRoute(entity: Entity, last?: HexPosition) {
  if (!last || 'income' in entity) return []
  const route = movementRoute(entity)
  if (!route.length || hexDistance(route[0], last) !== 0) return []
  if (route.some((position, index) => index > 0 && hexDistance(route[index - 1], position) !== 1)) return []
  return route.map(point)
}

function footfalls(route: Point[]) {
  const count = (route.length - 1) * 3
  return Array.from({ length: count }, (_, i) => {
    const index = Math.floor(i / 3)
    const t = ((i % 3) + 0.24) / 3
    const a = route[index],
      b = route[index + 1]
    const side = i % 2 ? 0.056 : -0.056
    return {
      x: a.x + (b.x - a.x) * t + side * (b.z - a.z),
      z: a.z + (b.z - a.z) * t - side * (b.x - a.x),
      at: (i + 0.24) / count,
    }
  })
}

function bearing(from: Point, to: Point) {
  return Math.atan2(to.x - from.x, to.z - from.z)
}

function walk(pose: Pose, route: Point[], progress: number) {
  const step = progress * (route.length - 1)
  const index = Math.min(Math.floor(step), route.length - 2)
  const start = route[index]
  const end = route[index + 1]
  pose.x = start.x + (end.x - start.x) * (step - index)
  pose.z = start.z + (end.z - start.z) * (step - index)
  pose.gaitPhase = step - index
  pose.stride = progress < 1 ? Math.sin(step * Math.PI * 4) : 0
  pose.yaw = bearing(start, end)
}

// Sample every unit before resolving tracking attacks so targets move independently
// of the order they appear in the response. Fixed attacks always land on their hex.
export function prepareFrame(state: BattleState, prior?: BattleState) {
  const last = new Map(prior?.units?.map(unit => [unit.id, unit]))
  const hits = new Map<string, number[]>()
  const visible = living(state)
  for (const entity of visible) {
    if (entity.attackOutcome !== 'hit' || !entity.attackTargetPosition || !entity.attackTargetId) continue
    const times = hits.get(entity.attackTargetId) ?? []
    times.push(impactTime(entity))
    hits.set(entity.attackTargetId, times)
  }
  const buildings = new Set(state.buildings?.map(b => b.id))
  const entries = visible.map(entity => {
    const previous = last.get(entity.id)
    const route = recordedRoute(entity, previous?.position)
    const running = route.length > 2 || (previous && movementRoute(previous).length > 1)
    return {
      entity,
      route,
      running,
      steps: route.length ? footfalls(route) : undefined,
      destination: point(entity.position),
    }
  })
  return (progress: number): Pose[] => {
    const poses = entries.map(({ entity, route, running, steps, destination }): Pose => {
      const yaw = entity.factionId === state.factions?.[0]?.factionId ? Math.PI / 2 : -Math.PI / 2
      const pose: Pose = { entity, ...destination, stride: 0, yaw }
      for (const impact of hits.get(entity.id) ?? []) {
        if (progress <= impact || progress >= 1) continue
        const p = (progress - impact) / (1 - impact)
        const weight = Math.sin(Math.PI * Math.sqrt(p)) * (1 - p)
        pose.reaction = Math.max(pose.reaction ?? 0, weight)
      }
      if (route.length) {
        walk(pose, route, progress)
        pose.steps = steps
        pose.gait = running ? 'Run' : 'Walk'
      }
      return pose
    })
    const byId = new Map(poses.map(pose => [pose.entity.id, pose]))
    for (const pose of poses) {
      const { entity } = pose
      if (!entity.attackTargetPosition) continue
      const fixed = 'attackMode' in entity && entity.attackMode === 'position'
      const target = !fixed && entity.attackTargetId ? byId.get(entity.attackTargetId) : undefined
      pose.target = target ? { x: target.x, z: target.z } : point(entity.attackTargetPosition)
      pose.yaw = bearing(pose, pose.target)
      if (entity.attackTargetId && buildings.has(entity.attackTargetId)) pose.targetBuilding = true
    }
    return poses
  }
}
