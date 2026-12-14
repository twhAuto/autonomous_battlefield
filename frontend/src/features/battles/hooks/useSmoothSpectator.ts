// One bounded queue per viewer and attempt. Ordinary status polls are the
// high-water mark. Request a short state-only batch only when a tick is missing.
import { useEffect, useEffectEvent, useState } from 'react'
import { getSpectatorFrames, type BattleRun, type BattleState } from '../api/battles'

export function viewingInterval(duration = '1s') {
  const match = /^(\d+(?:\.\d+)?)(ms|s)$/.exec(duration)
  const ms = match ? Number(match[1]) * (match[2] === 's' ? 1000 : 1) : 1000
  return ms > 0 ? ms : 1000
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
  // A freshly staged match can finish before its first status response.
  // Only that navigation starts from the opening. Manually enabling the
  // viewer joins at the latest tick, and history links open on results.
  const [mode, setMode] = useState<'opening' | 'live' | 'join'>(preference?.smooth ? 'opening' : 'live')
  const [queue, setQueue] = useState<Timeline | null>(null)
  const [failed, setFailed] = useState(false)
  const interval = battle?.spectatorTickMs ?? preference?.interval ?? viewingInterval()
  const id = battle?.id
  const attempt = battle?.attempt
  const latest = battle?.state
  const running = battle?.status === 'running'
  const eligible = mode !== 'live' && id && attempt && latest && battle.status !== 'queued'
  const current = eligible && queue?.id === id && queue.attempt === attempt && queue.shown.tick <= latest.tick
    ? queue : null
  const opening = !!eligible && mode === 'opening' && !current && latest.tick > 0

  useEffect(() => {
    if (!eligible || !latest) {
      setQueue(null)
      return
    }
    if (opening) return
    setQueue(previous => {
      if (previous?.id === id && previous.attempt === attempt && previous.shown.tick <= latest.tick) return previous
      return running ? { id, attempt, shown: latest, pending: [] } : null
    })
  }, [eligible, latest, running, id, attempt, opening])

  const next = current && current.pending.length < refillBelow ? tail(current).tick + 1 : null
  const needed = opening ? 0 : latest && next !== null && next <= latest.tick ? next : null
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
      if (opening) {
        const [shown, ...pending] = batch.states
        setQueue({ id, attempt, shown, pending })
      } else {
        setQueue(q => append(q, batch.states))
      }
    }).catch(() => {
      if (controller.signal.aborted) return
      setFailed(true)
      setMode('live')
    })
    return () => controller.abort()
  }, [id, attempt, needed, single, opening])

  const ready = !!(current?.pending.length && latest && current.pending[0].tick <= latest.tick && !battle?.paused)
  const advance = useEffectEvent(() => {
    if (!ready || !current) return
    // Preserve any prefetched frames, but never step twice before the viewer
    // has rendered the preceding tick.
    setQueue(q => q && q.shown === current.shown && q.pending.length
      ? { ...q, shown: q.pending[0], pending: q.pending.slice(1) } : q)
  })
  // Keep a steady clock across frames so rendering time does not get added
  // to each selected interval. Pause it while waiting for the next state.
  useEffect(() => {
    if (!ready) return
    const timer = setInterval(advance, interval)
    return () => clearInterval(timer)
  }, [ready, interval, id, attempt])

  const behind = !!(current && latest && current.shown.tick < latest.tick)
  const delayed = behind && current && battle ? {
    ...battle, currentTick: current.shown.tick, state: current.shown, result: null,
    status: 'running' as const, production: undefined,
  } : battle
  return {
    displayed: delayed, behind, interval, failed, opening,
    frameInterval: current ? interval : undefined,
    active: !!current && (running || behind),
    revision: current ? -current.attempt : (attempt ?? 0),
    buffering: behind && !ready && !battle?.paused,
    toggle() {
      setFailed(false)
      setMode(mode === 'live' ? 'join' : 'live')
    },
  }
}
export type Spectator = ReturnType<typeof useSmoothSpectator>
