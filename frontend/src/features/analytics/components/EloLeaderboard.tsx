// Elo is independent of the detailed report's recent-battle cap.
import { useState } from 'react'
import { Link } from 'react-router-dom'
import type { EloHistory } from '../api/analytics'
import { eloName, standings, type Standing } from '../elo'
import { MatchChanges, useElo } from './EloMatch'
import { EloChart } from './EloChart'

const provisionalGames = 10

export function EloLeaderboard() {
  const { history, failed, params } = useElo()
  const [cursor, setCursor] = useState<number | null>(null)
  if (failed) return <p className="field-hint">Elo history unavailable.</p>
  if (!history) return <output className="analytics-loading">Loading Elo history…</output>
  const total = history.matches.length
  const count = cursor ?? total
  const match = history.matches[count - 1]
  const rows = standings(history, count)
  return (
    <section className="analytics-section elo-board" aria-label="Elo leaderboard">
      <div className="section-label">
        <span>{params.get('leagueId') ? 'LEAGUE ELO' : 'ELO LEADERBOARD'}</span>
        <span>{total} RATED</span>
      </div>
      <p className="field-hint">
        {history.selfPlay} self-play battles skipped · {history.excludedForFallback} excluded for fallbacks
      </p>
      {match ? (
        <>
          <div className="elo-history">
            <div className="elo-cursor">
              <label htmlFor="elo-at">
                Rated battle {count} of {total} · v{match.rulesVersion}
                {match.fallback && ' · Fallback used'}
              </label>
              <Link to={{ pathname: '/battles/' + encodeURIComponent(match.battleId), search: params.toString() }}>
                View battle →
              </Link>
            </div>
            <input
              id="elo-at"
              type="range"
              min={1}
              max={total}
              value={count}
              disabled={total === 1}
              onChange={event => setCursor(event.currentTarget.valueAsNumber)}
            />
            <MatchChanges history={history} match={match} />
          </div>
          <RatingsTable history={history} rows={rows} />
          <p className="field-hint">
            * Provisional until {provisionalGames} rated battles. Ratings start at 1,500. Upsets earn more points than
            expected wins.
          </p>
          <EloChart history={history} rows={rows} count={count} />
        </>
      ) : (
        <p>No rated battles match. Choose different controllers or widen the filters.</p>
      )}
    </section>
  )
}

function RatingsTable({ history, rows }: Readonly<{ history: EloHistory; rows: Standing[] }>) {
  let rank = 0
  return (
    <div className="analytics-scroll">
      <table className="analytics-table elo-table">
        <caption className="visually-hidden">Elo rankings</caption>
        <thead>
          <tr>
            <th scope="col">Rank</th>
            <th scope="col">Controller</th>
            <th scope="col">Elo</th>
            <th scope="col">Peak</th>
            <th scope="col">Rated</th>
            <th scope="col">W–D–L</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((row, i) => {
            if (!i || row.rating !== rows[i - 1].rating) rank = i + 1
            return (
              <tr key={row.index} className={rank === 1 ? 'elo-leader' : ''}>
                <td>#{rank}</td>
                <th scope="row">
                  {eloName(history, row.index)}
                  <span className="elo-mobile">
                    Peak {Math.round(row.peak)} · {row.games} rated
                  </span>
                </th>
                <td>
                  <strong>{Math.round(row.rating)}</strong>
                  {row.games < provisionalGames && '*'}
                </td>
                <td>{Math.round(row.peak)}</td>
                <td>{row.games}</td>
                <td>
                  {row.wins}–{row.draws}–{row.losses}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
