// The tactical map, preview and replay world share pointy-top, odd-row hexes.
import type { BattleUnit, HexPosition } from '../api/battles'

export function centerOf(position: HexPosition) {
  return hexCenter(position, 24)
}

export function hexCenter(position: HexPosition, radius: number) {
  return { x: Math.sqrt(3) * radius * (position.x + 0.5 * (position.y & 1)), y: radius * 1.5 * position.y }
}

export function hexDistance(a: HexPosition, b: HexPosition) {
  const aq = a.x - (a.y - (a.y & 1)) / 2
  const bq = b.x - (b.y - (b.y & 1)) / 2
  return (Math.abs(aq - bq) + Math.abs(aq + a.y - bq - b.y) + Math.abs(a.y - b.y)) / 2
}

// Legacy snapshots can prove one adjacent step, never an intermediate route.
export function movementRoute(unit: BattleUnit): HexPosition[] {
  const path = unit.movementPath
  if (path && path.length > 1 && hexDistance(path[path.length - 1], unit.position) === 0) return path
  return unit.movedFrom && hexDistance(unit.movedFrom, unit.position) === 1 ? [unit.movedFrom, unit.position] : []
}
