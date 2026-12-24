// Two controller histories share a match axis. Each rating holds until that
// controller plays again, including when a third controller is involved.
import { useState } from 'react'
import type { EloHistory } from '../api/analytics'
import { eloName, type Standing } from '../elo'

function series(history: EloHistory, index: number, count: number) {
  const points = [{ game: 0, rating: 1500 }]
  for (let game = 1; game <= count; game++) {
    const side = history.matches[game - 1].sides.find(s => s.controller === index)
    if (side) points.push({ game, rating: side.after })
  }
  return points
}

export function EloChart({ history, rows, count }: Readonly<{ history: EloHistory; rows: Standing[]; count: number }>) {
  const [selection, setSelection] = useState([rows[0].index, rows[1].index])
  const first = rows.find(r => r.index === selection[0]) ?? rows[0]
  const second =
    rows.find(r => r.index !== first.index && r.index === selection[1]) ?? rows.find(r => r.index !== first.index)!
  const lines = [
    {
      style: 'Solid',
      label: 'First controller',
      row: first,
      other: second,
      points: series(history, first.index, count),
    },
    {
      style: 'Dashed',
      label: 'Second controller',
      row: second,
      other: first,
      points: series(history, second.index, count),
    },
  ]
  const range = lines
    .flatMap(line => line.points)
    .reduce((extent, point) => Math.max(extent, Math.abs(point.rating - 1500)), 1)
  const bound = Math.ceil(range / 25) * 25
  const y = (rating: number) => 80 - ((rating - 1500) * 72) / bound
  const name = (row: Standing) => eloName(history, row.index)
  return (
    <div className="elo-chart">
      <h3>Rating history</h3>
      <div className="elo-choices">
        {lines.map(({ style, label, row: current, other }) => (
          <label key={style}>
            <span>
              {style} · {Math.round(current.rating)}
            </span>
            <select
              aria-label={label}
              value={current.index}
              onChange={event =>
                setSelection(lines.map(line => (line.style === style ? Number(event.target.value) : line.row.index)))
              }
            >
              {rows.map(row => (
                <option key={row.index} value={row.index} disabled={row.index === other.index}>
                  {name(row)}
                </option>
              ))}
            </select>
          </label>
        ))}
      </div>
      <figure
        className="elo-plot"
        aria-label={`Elo through ${count} rated battles. ${name(first)} at ${Math.round(first.rating)}, ${name(second)} at ${Math.round(second.rating)}.`}
      >
        <div aria-hidden="true">
          {[1500 + bound, 1500, 1500 - bound].map(tick => (
            <span key={tick}>{tick}</span>
          ))}
        </div>
        <svg viewBox="0 0 600 160" preserveAspectRatio="none" aria-hidden="true">
          {[8, 80, 152].map(tick => (
            <line key={tick} x1={0} x2={600} y1={tick} y2={tick} stroke="var(--line)" />
          ))}
          {lines.map(({ style, points }) => (
            <path
              key={style}
              vectorEffect="non-scaling-stroke"
              fill="none"
              strokeWidth={2}
              stroke={style === 'Solid' ? 'var(--lime)' : 'var(--elo-alt)'}
              strokeDasharray={style === 'Dashed' ? '6 4' : undefined}
              d={
                'M0 80' +
                points
                  .slice(1)
                  .map(p => ` H${(p.game * 600) / count} V${y(p.rating)}`)
                  .join('') +
                ' H600'
              }
            />
          ))}
        </svg>
      </figure>
      <div className="elo-cursor">
        <span>Start</span>
        <span>Rated battle {count}</span>
      </div>
    </div>
  )
}
