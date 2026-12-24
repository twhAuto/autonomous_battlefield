import { useCallback, useEffect, useState, type ReactNode } from 'react'
import type { BattleMap, BattleState } from '../api/battles'
import { defaultLighting, type LightingId, type UnitDetail } from '../world/settings'
import { BattleWorld } from './BattleWorld'
import { HexBattleMap } from './HexBattleMap'

type Mode = '2d' | 'loading' | '3d' | 'failed'

export function useBattleView() {
  const [mode, setMode] = useState<Mode>('2d')
  const [lighting, setLighting] = useState<LightingId>(defaultLighting)
  const [detail, setDetail] = useState<UnitDetail>('high')
  const ready = useCallback(() => setMode(current => (current === 'loading' ? '3d' : current)), [])
  const failed = useCallback(() => setMode('failed'), [])
  return { mode, setMode, lighting, setLighting, detail, setDetail, ready, failed }
}
type View = ReturnType<typeof useBattleView>

function Fullscreen({ replay }: Readonly<{ replay: boolean }>) {
  const [expanded, setExpanded] = useState(false)
  const [error, setError] = useState(false)
  useEffect(() => {
    const change = () => setExpanded(!!document.fullscreenElement)
    document.addEventListener('fullscreenchange', change)
    return () => document.removeEventListener('fullscreenchange', change)
  }, [])
  if (!document.fullscreenEnabled) return null
  return (
    <>
      <button
        type="button"
        className="text-button"
        onClick={event => {
          setError(false)
          const stage = event.currentTarget.closest(replay ? '.replay-stage' : '.replay-world')!
          const action = expanded ? document.exitFullscreen() : stage.requestFullscreen()
          void action.catch(() => setError(true))
        }}
      >
        {expanded ? 'Exit fullscreen' : 'Fullscreen'}
      </button>
      {error && <output>Fullscreen unavailable</output>}
    </>
  )
}

export function ViewControls({
  view,
  disabled,
  replay = false,
}: Readonly<{ view: View; disabled?: boolean; replay?: boolean }>) {
  const { mode, setMode } = view
  return (
    <>
      <fieldset className="replay-controls__views" aria-label={replay ? 'Replay view' : 'Battle view'}>
        <button type="button" aria-label="2D tactical map" aria-pressed={mode !== '3d'} onClick={() => setMode('2d')}>
          2D
        </button>
        <button
          type="button"
          aria-label="3D battlefield"
          aria-pressed={mode === '3d'}
          disabled={disabled || mode === 'loading'}
          onClick={() => {
            if (mode !== '3d') setMode('loading')
          }}
        >
          3D
        </button>
      </fieldset>
      {(replay || mode === '3d') && <Fullscreen replay={replay} />}
      {mode === 'loading' && <output>Loading 3D…</output>}
      {mode === 'failed' && (
        <output className="replay-controls__error">
          3D graphics unavailable. {replay ? 'The replay' : 'The battle'} continues in 2D.
        </output>
      )}
    </>
  )
}

// Only the owner of this component supplies ticks. A replay uses its timeline,
// while the live page supplies the same spectator snapshots as its tactical map.
export function Battlefield({
  map,
  names,
  state,
  view,
  contestedTerritory,
  duration,
  revision,
  final,
  liveStatus,
  covered,
  actions,
}: Readonly<{
  map: BattleMap
  names: Map<string, string>
  state?: BattleState
  view: View
  contestedTerritory?: boolean
  duration: number
  revision: number
  final: boolean
  liveStatus?: string
  covered?: boolean
  actions?: ReactNode
}>) {
  const live = liveStatus !== undefined
  const toolbar = live && (
    <>
      {actions}
      <ViewControls view={view} />
      {view.mode === '3d' && liveStatus !== 'smooth' && (
        <small className="battle-world-status" data-state={liveStatus}>
          {liveStatus}
        </small>
      )}
    </>
  )
  return (
    <>
      {(view.mode === 'loading' || view.mode === '3d') && (
        <BattleWorld
          map={map}
          names={names}
          final={final}
          state={state}
          duration={duration}
          seekVersion={revision}
          lightingId={view.lighting}
          onLighting={view.setLighting}
          detail={view.detail}
          onDetail={view.setDetail}
          onReady={view.ready}
          onFailure={view.failed}
          covered={covered}
          actions={toolbar}
        />
      )}
      {state && view.mode !== '3d' && (
        <HexBattleMap
          allowFullscreen={live || !document.fullscreenEnabled}
          map={map}
          state={state}
          factionNames={names}
          covered={covered}
          contestedTerritory={contestedTerritory}
          actions={toolbar}
        />
      )}
    </>
  )
}
