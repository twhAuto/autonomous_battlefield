// One bounded queue per viewer and attempt. Ordinary status polls are the
// high-water mark. Request a short state-only batch only when a tick is missing.
import { useEffect, useState } from 'react'
import { getSpectatorFrames, type BattleRun, type BattleState } from '../api/battles'

export function viewingInterval(duration = '1s') {
  const match = /^(\d+(?:\.\d+)?)(ms|s)$/.exec(duration)
  const ms = match ? Number(match[1]) * (match[2] === 's' ? 1000 : 1) : 1000
  return Math.max(1000, Math.round(ms * 1.2))
}

interface Timeline {
  id: string
  attempt: number
  shown: BattleState
  pending: BattleState[]
}

const tail = (q: Timeline) => q.pending.at(-1) ?? q.shown
const refillBelow = 4

function append(q: Timeline | null, frames: BattleState[]) {
  if (!q || frames[0].tick !== tail(q).tick + 1) return q
  return { ...q, pending: [...q.pending, ...frames] }
}

export interface SpectatorPreference {
  smooth: boolean
  interval: number
}

export function useSmoothSpectator(battle: BattleRun | null, preference?: SpectatorPreference) {
  const [enabled, setEnabled] = useState(preference?.smooth === true)
  const [queue, setQueue] = useState<Timeline | null>(null)
  const [failed, setFailed] = useState(false)
  const interval = preference?.interval ?? viewingInterval()
  const id = battle?.id
  const attempt = battle?.attempt
  const latest = battle?.state
  const running = battle?.status === 'running'
  const eligible = enabled && id && attempt && latest && battle.status !== 'queued'
  const current = eligible && queue?.id === id && queue.attempt === attempt && queue.shown.tick <= latest.tick
    ? queue : null

  useEffect(() => {
    if (!eligible || !latest) {
      setQueue(null)
      return
    }
    setQueue(previous => {
      if (previous?.id === id && previous.attempt === attempt && previous.shown.tick <= latest.tick) return previous
      // Joining an existing match starts at its current snapshot. Opening an
      // already settled match always shows its results.
      return running ? { id, attempt, shown: latest, pending: [] } : null
    })
  }, [eligible, latest, running, id, attempt])

  const next = current && current.pending.length < refillBelow ? tail(current).tick + 1 : null
  const needed = latest && next !== null && next <= latest.tick ? next : null
  const single = latest?.tick === needed ? latest : null
  useEffect(() => {
    if (!id || !attempt || needed === null) return
    if (single) {
      setQueue(q => append(q,[single]))
      return
    }
    const controller = new AbortController()
    void getSpectatorFrames(id, attempt, needed, controller.signal).then(batch => {
      if (controller.signal.aborted) return
      if (batch.battleId !== id || batch.attempt !== attempt || !batch.states.length ||
        batch.states.some((s,i) => s.battleId !== id || s.tick !== needed+i)) {
        throw new Error('Unexpected spectator frames')
      }
      setQueue(q => append(q, batch.states))
    }).catch(() => {
      if (controller.signal.aborted) return
      setFailed(true)
      setEnabled(false)
    })
    return () => controller.abort()
  }, [id, attempt, needed, single])

  const tick = current?.shown.tick
  const ready = !!(current?.pending.length && latest && current.pending[0].tick <= latest.tick && !battle?.paused)
  // Polls and prefetches must not restart a running display timer.
  useEffect(() => {
    if (!ready) return
    const timer = setTimeout(() => {
      setQueue(q => q && q.pending.length ? { ...q, shown: q.pending[0], pending: q.pending.slice(1) } : q)
    }, interval)
    return () => clearTimeout(timer)
  }, [ready, interval, id, attempt, tick])

  const behind = !!(current && latest && current.shown.tick < latest.tick)
  const delayed = behind && current && battle ? {
    ...battle, currentTick: current.shown.tick, state: current.shown, result: null,
    status: 'running' as const, production: undefined,
  } : battle
  return {
    displayed: delayed, behind, interval, failed,
    active: !!current && (running || behind),
    revision: current ? -current.attempt : (attempt ?? 0),
    buffering: behind && !ready && !battle?.paused,
    toggle() {
      setFailed(false)
      setEnabled(!enabled)
    },
  }
}
export type Spectator = ReturnType<typeof useSmoothSpectator>
