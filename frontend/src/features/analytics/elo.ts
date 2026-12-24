// Rank a prefix of the server's replay without recalculating or rounding its ratings.
import { controllerName, type AnalyticsController, type EloHistory } from './api/analytics'

export interface Standing {
  index: number
  rating: number
  peak: number
  games: number
  wins: number
  draws: number
  losses: number
}

export function standings(history: EloHistory, count: number) {
  const byController = new Map<number, Standing>()
  for (let i = 0; i < count; i++) {
    const match = history.matches[i]
    match.sides.forEach(({ controller: index, before, after }, side) => {
      const row = byController.get(index) ?? {
        index,
        rating: before,
        peak: before,
        games: 0,
        wins: 0,
        draws: 0,
        losses: 0,
      }
      row.rating = after
      row.peak = Math.max(row.peak, after)
      row.games++
      const score = side === 0 ? match.score : 1 - match.score
      if (score === 1) row.wins++
      else if (score === 0) row.losses++
      else row.draws++
      byController.set(index, row)
    })
  }
  return [...byController.values()].sort((a, b) => b.rating - a.rating || b.games - a.games || a.index - b.index)
}

// Keep the execution path visible when the same model runs as both CLI and API.
function shortName(c: AnalyticsController) {
  if (c.type === 'scripted') return 'Deterministic · Scripted'
  return [controllerName(c), c.runtime?.toUpperCase()].filter(Boolean).join(' · ')
}

export function eloName(history: EloHistory, index: number) {
  const c = history.controllers[index]
  const label = shortName(c)
  const ambiguous = history.controllers.some((other, i) => i !== index && shortName(other) === label)
  return ambiguous ? [label, c.profileId, c.provider].filter(Boolean).join(' · ') : label
}

// Keep sub-point movements visible even when both ratings round to the same integer.
const ratingText = new Intl.NumberFormat('en', { useGrouping: false, maximumFractionDigits: 2 })
function formatDelta(delta: number) {
  if (delta !== 0 && Math.abs(delta) < 0.005) {
    return delta > 0 ? 'gain <0.01' : 'loss <0.01'
  }
  const sign = delta > 0 ? '+' : ''
  return sign + ratingText.format(delta)
}

export function eloChange(before: number, after: number) {
  return `${ratingText.format(before)} → ${ratingText.format(after)} (${formatDelta(after - before)})`
}
