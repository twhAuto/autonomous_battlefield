// Everything in a pose comes from the displayed state and, during playback, its predecessor.
import type { BattleBuilding, BattleState, BattleUnit, HexPosition } from '../api/battles'
import { hexCenter, hexDistance, movementRoute } from '../presentation/hex'

export type Entity = BattleBuilding | BattleUnit
export interface Point { x: number; z: number }
export interface Pose extends Point {
  entity: Entity
  stride: number
  gait?: 'Walk' | 'Run'
  yaw: number
  target?: Point
}
export interface WorldFrame {
  state: BattleState
  seekVersion: number
  duration: number
}

export function point(hex: HexPosition): Point {
  const { x, y } = hexCenter(hex, 1)
  return { x, z: y }
}

export function canAnimate(previous: WorldFrame | undefined, current: WorldFrame) {
  return current.duration > 0 && previous?.seekVersion === current.seekVersion &&
    previous.state.battleId === current.state.battleId && previous.state.tick + 1 === current.state.tick
}

export function living(state: BattleState): Entity[] {
  return [...state.buildings ?? [], ...state.units ?? []].filter(entity => entity.health > 0)
}

function recordedRoute(entity: Entity, last?: HexPosition) {
  if (!last || 'income' in entity) return []
  const route = movementRoute(entity)
  if (!route.length || hexDistance(route[0], last) !== 0) return []
  if (route.some((position, index) => index > 0 && hexDistance(route[index - 1], position) !== 1)) return []
  return route.map(point)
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
  pose.stride = progress < 1 ? Math.sin(step * Math.PI * 4) : 0
  pose.yaw = bearing(start, end)
}

// Sample every unit before resolving tracking attacks so targets move independently
// of the order they appear in the response. Fixed attacks always land on their hex.
export function prepareFrame(state: BattleState, prior?: BattleState) {
  const last = new Map(prior?.units?.map(unit => [unit.id, unit]))
  const entries = living(state).map(entity => {
    const previous = last.get(entity.id)
    const route = recordedRoute(entity, previous?.position)
    const running = route.length > 2 || (previous && movementRoute(previous).length > 1)
    return { entity, route, running, destination: point(entity.position) }
  })
  return (progress: number): Pose[] => {
    const poses = entries.map(({ entity, route, running, destination }): Pose => {
      const yaw = entity.factionId === state.factions?.[0]?.factionId ? Math.PI / 2 : -Math.PI / 2
      const pose: Pose = { entity, ...destination, stride: 0, yaw }
      if (route.length) {
        walk(pose, route, progress)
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
    }
    return poses
  }
}
