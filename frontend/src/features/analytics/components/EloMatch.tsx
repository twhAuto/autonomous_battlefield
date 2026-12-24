// Shared result strip for the history cursor and completed battle results.
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { getElo, statisticsFilters, type EloHistory, type EloMatch } from '../api/analytics'
import { eloChange, eloName } from '../elo'

export function useElo(battleId = '') {
  const [params] = useSearchParams()
  const { leagueId, rulesVersion, excludeFallback } = statisticsFilters(params)
  const [history, setHistory] = useState<EloHistory | null>(null)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    getElo({ leagueId, rulesVersion, excludeFallback }, battleId, controller.signal)
      .then(result => {
        if (!controller.signal.aborted) setHistory(result)
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true)
      })
    return () => controller.abort()
  }, [leagueId, rulesVersion, excludeFallback, battleId])
  return { history, failed, params }
}

function resultLabel(score: number) {
  if (score === 0.5) return 'Draw'
  return score === 1 ? 'Win' : 'Loss'
}

export function MatchChanges({ history, match }: Readonly<{ history: EloHistory; match: EloMatch }>) {
  return (
    <div className="elo-changes" aria-live="polite">
      {match.sides.map(({ controller, before, after }, side) => {
        const score = side === 0 ? match.score : 1 - match.score
        return (
          <div key={controller}>
            <span>
              {resultLabel(score)} · {eloName(history, controller)}
            </span>
            <strong className={after >= before ? 'elo-positive' : 'elo-negative'}>{eloChange(before, after)}</strong>
          </div>
        )
      })}
    </div>
  )
}

export function BattleElo({ id }: Readonly<{ id: string }>) {
  const [params] = useSearchParams()
  return <BattleRating key={id + params.toString()} id={id} />
}

function BattleRating({ id }: Readonly<{ id: string }>) {
  const { history, failed, params } = useElo(id)
  if (failed) return <p className="field-hint">Elo unavailable.</p>
  if (!history) return null
  const match = history.matches[0]
  if (!match) {
    if (history.selfPlay) return <p className="field-hint">Unrated · Both sides used the same controller.</p>
    if (history.excludedForFallback) return <p className="field-hint">Unrated · A model used a fallback.</p>
    return null
  }
  const { rulesVersion, leagueId, excludeFallback } = statisticsFilters(params)
  return (
    <section className="battle-elo" aria-label="Elo changes">
      <div className="section-label">
        <span>
          {leagueId ? 'LEAGUE ELO' : 'ELO'} · {rulesVersion === 'all' ? 'ALL RULES' : 'v' + match.rulesVersion}
        </span>
        <span>{excludeFallback ? 'FALLBACKS EXCLUDED' : 'FALLBACKS INCLUDED'}</span>
      </div>
      <MatchChanges history={history} match={match} />
    </section>
  )
}
