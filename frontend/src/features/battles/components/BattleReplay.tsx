// Replaces the live faction strips and map with a recorded replay: playback controls
// above the frame's battlefield.

import { useCallback, useEffect, useState } from 'react'
import type { BattleMap, BattleRun, DecisionHistory } from '../api/battles'
import { replaySpeeds, replayTickMilliseconds, useBattleReplay, type BattleReplayControls, type ReplaySpeed } from '../hooks/useBattleReplay'
import { FactionSummaries } from './FactionSummaries'
import { HexBattleMap } from './HexBattleMap'
import { ReplayWorld } from './ReplayWorld'
import { defaultLighting, type LightingId, type UnitDetail } from '../world/settings'

type View = '2d' | 'loading' | '3d' | 'failed'

export function BattleReplay({ battle, map, decisions, decisionMessage, participantNames, onExit }: Readonly<{
  battle: BattleRun
  map: BattleMap
  decisions: DecisionHistory[]
  decisionMessage: string
  participantNames: Map<string, string>
  onExit: () => void
}>) {
  const replay = useBattleReplay(battle.id, battle.currentTick)
  const frame = replay.frame
  const [view, setView] = useState<View>('2d')
  const [lighting, setLighting] = useState<LightingId>(defaultLighting)
  const [detail, setDetail] = useState<UnitDetail>('high')
  const ready = useCallback(() => setView(current => current === 'loading' ? '3d' : current), [])
  const failed = useCallback(() => setView('failed'), [])
  const duration = replay.playing && !replay.buffering ? replayTickMilliseconds / replay.speed : 0
  return <>
    {frame
      ? <FactionSummaries battle={{ ...battle, currentTick: frame.tick, state: frame.state }} decisions={decisions} decisionMessage={decisionMessage} />
      : <section className="faction-summaries" aria-label="Faction summaries" />}
    <div className="battle-map-column replay-stage">
      <ReplayControls replay={replay} finalTick={battle.currentTick} onExit={onExit} view={view} setView={setView} />
      {(view === 'loading' || view === '3d') &&
        <ReplayWorld map={map} names={participantNames} finalTick={battle.currentTick} state={frame?.state} duration={duration} seekVersion={replay.seekVersion}
          lightingId={lighting} onLighting={setLighting} detail={detail} onDetail={setDetail} onReady={ready} onFailure={failed} />}
      {frame && view !== '3d' && <HexBattleMap allowFullscreen={!document.fullscreenEnabled} map={map} state={frame.state} factionNames={participantNames} contestedTerritory={battle.contestedTerritory} />}
      {!frame && !replay.error && <output className="replay-loading">Loading replay…</output>}
    </div>
  </>
}

function ExpandReplay() {
  const [expanded, setExpanded] = useState(false)
  const [error, setError] = useState(false)
  useEffect(() => {
    const change = () => setExpanded(!!document.fullscreenElement)
    document.addEventListener('fullscreenchange', change)
    return () => document.removeEventListener('fullscreenchange', change)
  }, [])
  if (!document.fullscreenEnabled) return null
  return <>
    <button type="button" className="text-button" onClick={event => {
      setError(false)
      const stage = event.currentTarget.closest('.replay-stage')!
      const action = expanded ? document.exitFullscreen() : stage.requestFullscreen()
      void action.catch(() => setError(true))
    }}>{expanded ? 'Exit fullscreen' : 'Fullscreen'}</button>
    {error && <output>Fullscreen unavailable</output>}
  </>
}

function ReplayControls({ replay, finalTick, onExit, view, setView }: Readonly<{
  replay: BattleReplayControls; finalTick: number; onExit: () => void
  view: View; setView: (view: View) => void
}>) {
  return <section className="replay-controls" aria-label="Replay controls">
    <div className="replay-controls__buttons">
      <button type="button" aria-label="Restart replay" disabled={replay.tick === 0} onClick={() => { replay.pause(); replay.seek(0) }}>⏮</button>
      <button type="button" aria-label="Previous tick" disabled={replay.tick === 0} onClick={() => replay.step(-1)}>‹</button>
      {replay.playing
        ? <button type="button" className="replay-controls__play" onClick={replay.pause}>PAUSE</button>
        : <button type="button" className="replay-controls__play" disabled={!replay.frame} onClick={replay.play}>PLAY</button>}
      <button type="button" aria-label="Next tick" disabled={replay.tick >= finalTick} onClick={() => replay.step(1)}>›</button>
    </div>
    <label className="replay-controls__timeline">
      <span>Replay tick</span>
      <input type="range" min={0} max={finalTick} value={replay.tick} onChange={(event) => replay.seek(Number(event.target.value))} />
    </label>
    <output className="replay-controls__tick" aria-live="off">TICK <strong>{replay.tick}</strong> / {finalTick}{replay.buffering ? ' · BUFFERING' : ''}</output>
    <label className="replay-controls__speed">
      <span>Speed</span>
      <select value={replay.speed} onChange={(event) => replay.setSpeed(Number(event.target.value) as ReplaySpeed)}>
        {replaySpeeds.map((speed) => <option key={speed} value={speed}>{speed}×</option>)}
      </select>
    </label>
    <div className="replay-controls__views" role="group" aria-label="Replay view">
      <button type="button" aria-label="2D tactical map" aria-pressed={view !== '3d'} onClick={() => setView('2d')}>2D</button>
      <button type="button" aria-label="3D battlefield" aria-pressed={view === '3d'} disabled={!replay.frame || view === 'loading'}
        onClick={() => { if (view !== '3d') setView('loading') }}>3D</button>
    </div>
    <ExpandReplay />
    <button type="button" className="text-button" onClick={onExit}>EXIT REPLAY</button>
    {view === 'loading' && <output>Loading 3D…</output>}
    {view === 'failed' && <output className="replay-controls__error">3D graphics unavailable. The replay continues in 2D.</output>}
    {replay.error && <div className="replay-controls__error" role="alert">{replay.error} <button type="button" onClick={replay.retry}>Retry</button></div>}
  </section>
}
