// One bounded queue per viewer and attempt. Ordinary status polls are the
// high-water mark. Request a short state-only batch only when a tick is missing.
import { useEffect, useEffectEvent, useState } from 'react'
import { getSpectatorFrames, type BattleRun, type BattleState } from '../api/battles'
import { readPosition, savePosition, type PlaybackSpeed } from './spectatorPosition'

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

interface Playback {
  mode: 'opening' | 'live' | 'join'
  start: number
  paused: boolean
  speed: PlaybackSpeed
}

function initialPlayback(battle: BattleRun | null, smooth: boolean, key?: string): Playback {
  const saved = key && readPosition(key)
  const defaults = { start: 0, paused: false, speed: 1 } as const
  if (saved === 'live') return { ...defaults, mode: 'live' }
  if (saved && saved.attempt === battle?.attempt && saved.tick <= battle.currentTick) {
    return { mode: 'opening', start: saved.tick, paused: saved.paused, speed: saved.speed }
  }
  return { ...defaults, mode: smooth ? 'opening' : 'live' }
}

export function useSmoothSpectator(battle: BattleRun | null, preference?: SpectatorPreference, positionKey?: string) {
  const smooth = !!preference?.smooth
  const [attemptSeen, setAttemptSeen] = useState(battle?.attempt)
  const [playback, setPlayback] = useState(() => initialPlayback(battle, smooth, positionKey))
  if (battle && battle.attempt !== attemptSeen) {
    setAttemptSeen(battle.attempt)
    setPlayback(initialPlayback(battle, smooth, positionKey))
  }
  const { mode, start, paused, speed } = playback
  const [queue, setQueue] = useState<Timeline | null>(null)
  const [failed, setFailed] = useState(false)
  const interval = (battle?.spectatorTickMs ?? battle?.tickDurationMs ?? preference?.interval ?? viewingInterval()) / speed
  const id = battle?.id
  const attempt = battle?.attempt
  const latest = battle?.state
  const running = battle?.status === 'running'
  const eligible = mode !== 'live' && id && attempt && latest && battle.status !== 'queued'
  const current = eligible && queue?.id === id && queue.attempt === attempt && queue.shown.tick <= latest.tick
    ? queue : null
  const opening = !!eligible && mode === 'opening' && !current && latest.tick > start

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
  const needed = opening ? start : latest && next !== null && next <= latest.tick ? next : null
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
      setPlayback(previous => ({ ...previous, mode: 'live', paused: false }))
    })
    return () => controller.abort()
  }, [id, attempt, needed, single, opening])

  const ready = !!(current?.pending.length && latest && current.pending[0].tick <= latest.tick && !battle?.paused && !paused)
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
  const active = !!current && (running || behind)
  const tick = current?.shown.tick
  useEffect(() => {
    if (!positionKey || !attempt || opening || battle?.status === 'queued') return
    if (active && tick !== undefined) {
      savePosition(positionKey, { attempt, tick, paused, speed })
    } else if (mode === 'live' || !running) {
      // A refresh after leaving playback or reaching the end must stay live.
      savePosition(positionKey, 'live')
    }
  }, [positionKey, attempt, opening, battle?.status, active, tick, paused, speed, mode, running])
  const delayed = behind && current && battle ? {
    ...battle, currentTick: current.shown.tick, state: current.shown, result: null,
    status: 'running' as const, production: undefined,
  } : battle
  return {
    displayed: delayed, behind, interval, failed, opening,
    frameInterval: current ? (paused ? 0 : interval) : undefined,
    active, paused, speed, draining: behind && !running,
    exitLabel: running ? 'Go live' : 'Skip to results',
    revision: current ? -current.attempt : (attempt ?? 0),
    buffering: behind && !ready && !battle?.paused && !paused,
    togglePause() {
      setPlayback(previous => ({ ...previous, paused: !previous.paused }))
    },
    setSpeed(speed: PlaybackSpeed) {
      setPlayback(previous => ({ ...previous, speed }))
    },
    toggle() {
      setFailed(false)
      setPlayback(previous => ({ ...previous, mode: previous.mode === 'live' ? 'join' : 'live', paused: false }))
    },
  }
}
export type Spectator = ReturnType<typeof useSmoothSpectator>
