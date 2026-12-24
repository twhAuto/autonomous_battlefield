// Composes battle polling hooks, map and decision panels, event
// history, pause/resume/stop controls, after-action results over the map, and replay
// mode and a way back to the league for settled battles.

import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { usePermissions } from '../../auth/SessionContext'
import { Link, useLocation, useParams } from 'react-router-dom'
import {
  BattleApiError,
  pauseBattle,
  resumeBattle,
  stopBattle,
  type BattleMap,
  type BattleRun,
  type DecisionHistory,
} from '../api/battles'
import { useSmoothSpectator, type Spectator } from '../hooks/useSmoothSpectator'
import { SpectatorControls } from '../components/SpectatorControls'
import { Battlefield, useBattleView } from '../components/Battlefield'
import type { BattleControlState, BattleControlAction, ConnectionState } from '../types'
import { useDecisionHistory } from '../hooks/useDecisionHistory'
import { BattleInspector, type InspectorSize } from '../components/BattleInspector'
import { FactionSummaries } from '../components/FactionSummaries'
import { BattleReplay } from '../components/BattleReplay'
import {
  BattleHeader,
  BattleStatistics,
  battleTitleFor,
  Outcome,
  BattleControls,
  BattleState,
} from '../components/BattlePresentation'
import { battlePollMilliseconds, useBattleStatus } from '../hooks/useBattleStatus'
import { useBattleEventStream } from '../hooks/useBattleEventStream'

const battleControlStates: Record<BattleControlAction, BattleControlState> = {
  pause: 'pausing',
  resume: 'resuming',
  stop: 'stopping',
}

const battleControlRequests = {
  pause: pauseBattle,
  resume: resumeBattle,
  stop: stopBattle,
}

export function BattlePage() {
  const { id = '' } = useParams()
  const location = useLocation()
  // React Router uses the same "default" key for every directly opened URL.
  const entry = location.key === 'default' ? window.navigation?.currentEntry?.key : location.key
  const positionKey = entry && `spectator:${id}:${entry}`
  return <BattleDetail key={positionKey || id} id={id} positionKey={positionKey} />
}

function BattleConnection({
  connection,
  connectionMessage,
  retryConnection,
}: Readonly<{
  connection: ConnectionState
  connectionMessage: string
  retryConnection: () => void
}>) {
  if (connection === 'connecting') {
    return (
      <BattleState
        code="ESTABLISHING LINK"
        title="Locating battle"
        message="Connecting to the battle engine state…"
        loading
      />
    )
  }
  if (connection === 'reconnecting' || connection === 'error') {
    return (
      <BattleState code="BATTLE LINK INTERRUPTED" title="Battle unavailable" message={connectionMessage}>
        {connection === 'error' && (
          <button className="compact-action" type="button" onClick={retryConnection}>
            RETRY CONNECTION
          </button>
        )}
      </BattleState>
    )
  }
  return null
}

function useBattleControl(id: string, applyBattle: (battle: BattleRun) => void) {
  const [controlState, setControlState] = useState<BattleControlState>('idle')
  const [controlMessage, setControlMessage] = useState('')
  const runBattleControl = useCallback(
    async (action: BattleControlAction) => {
      setControlState(battleControlStates[action])
      setControlMessage('')
      try {
        const updated = await battleControlRequests[action](id)
        applyBattle(updated)
        setControlState('idle')
      } catch (error) {
        setControlState('error')
        setControlMessage(error instanceof BattleApiError ? error.message : 'The battle control could not be applied.')
      }
    },
    [applyBattle, id],
  )

  return { state: controlState, message: controlMessage, onControl: runBattleControl }
}

function BattleProgress({
  battle,
  engine,
  spectator,
  settled,
  canReplay,
  onReplay,
}: Readonly<{
  battle: BattleRun
  engine: BattleRun
  spectator: Spectator
  settled: boolean
  canReplay: boolean
  onReplay: () => void
}>) {
  const progress = Math.min(100, Math.round((engine.currentTick / engine.requestedTicks) * 100))
  return (
    <div className="battle-progress-panel">
      <p>
        {spectator.active ? 'Engine tick' : 'Tick'} <strong>{engine.currentTick}</strong> of {engine.requestedTicks}{' '}
        maximum
      </p>
      <progress
        className="battle-progress"
        aria-label="Tick limit used"
        max={battle.requestedTicks}
        value={engine.currentTick}
      >
        {progress}%
      </progress>
      {settled && (
        <div className="battle-progress-panel__actions">
          {canReplay && (
            <button className="compact-action" type="button" onClick={onReplay}>
              WATCH REPLAY
            </button>
          )}
          {battle.league && (
            <Link className="compact-action" to={`/leagues/${encodeURIComponent(battle.league.id)}`}>
              ← BACK TO LEAGUE
            </Link>
          )}
        </div>
      )}
    </div>
  )
}

function battleLayout(hasMap: boolean, showInspector: boolean, inspectorSize: InspectorSize) {
  return [
    'battle-cockpit',
    hasMap ? '' : 'battle-cockpit--events-only',
    showInspector ? `battle-cockpit--inspector-${inspectorSize}` : 'battle-cockpit--no-inspector',
  ]
    .filter(Boolean)
    .join(' ')
}

function BattleDetail({ id, positionKey }: Readonly<{ id: string; positionKey?: string }>) {
  const permissions = usePermissions()
  const { battle: engine, connection, connectionMessage, retryConnection, applyBattle } = useBattleStatus(id)
  const spectator = useSmoothSpectator(engine, useLocation().state?.spectator, positionKey)
  const battle = spectator.displayed
  const {
    selectedAttempt,
    setSelectedAttempt,
    events,
    eventCursor,
    eventHasMore,
    eventState,
    eventMessage,
    loadEventPage,
  } = useBattleEventStream(id, engine?.attempt, engine?.status)
  const { decisions: history, decisionMessage } = useDecisionHistory(id, engine)
  const decisions = battle && spectator.behind ? history.filter(item => item.targetTick <= battle.currentTick) : history
  const control = useBattleControl(id, applyBattle)
  const [inspectorSize, setInspectorSize] = useState<InspectorSize>('normal')
  const [replaying, setReplaying] = useState(false)
  const inspectorRail = useRef<HTMLButtonElement>(null)
  const previousInspectorSize = useRef(inspectorSize)
  // Keep keyboard focus on the control that replaces the one just hidden.
  useEffect(() => {
    const previous = previousInspectorSize.current
    previousInspectorSize.current = inspectorSize
    if (inspectorSize === 'hidden') inspectorRail.current?.focus()
    else if (previous === 'hidden') document.getElementById('inspector-selection')?.focus()
  }, [inspectorSize])

  const participantNames = useMemo(
    () => new Map(battle?.participants.map(participant => [participant.id, participant.name]) ?? []),
    [battle?.participants],
  )

  if (!battle || !engine) {
    return (
      <BattleConnection
        connection={connection}
        connectionMessage={connectionMessage}
        retryConnection={retryConnection}
      />
    )
  }
  if (spectator.opening) {
    return (
      <BattleState code="PLAYBACK" title="Loading playback" message="Preparing the battlefield…">
        <button className="compact-action" type="button" onClick={spectator.toggle}>
          {spectator.exitLabel}
        </button>
      </BattleState>
    )
  }
  const draining = spectator.draining

  const winnerName = battle.result?.winnerFactionId
    ? (participantNames.get(battle.result.winnerFactionId) ?? battle.result.winnerFactionId)
    : null
  const battleTitle = draining ? 'Watching the finish' : battleTitleFor(battle)
  const displayView = battle.map && battle.state ? { map: battle.map, state: battle.state } : null
  const settled = ['completed', 'stopped', 'failed'].includes(battle.status)

  const showInspector = permissions.inspect
  const layout = battleLayout(!!displayView, showInspector, inspectorSize)

  return (
    <>
      <div className={layout}>
        <BattleHeader
          battle={battle}
          battleTitle={battleTitle}
          connection={connection}
          connectionMessage={connectionMessage}
          retryConnection={retryConnection}
        >
          <BattleProgress
            battle={battle}
            engine={engine}
            spectator={spectator}
            settled={settled}
            canReplay={!!displayView && !replaying}
            onReplay={() => setReplaying(true)}
          />
          <aside
            className={`outcome-panel outcome-panel--${battle.paused ? 'paused' : battle.status}`}
            aria-label={settled ? 'Battle result' : 'Battle control'}
          >
            <div className="outcome-panel__summary">
              {draining ? (
                <>
                  <strong>Simulation finished</strong>
                  <p>{spectator.paused ? 'Playback paused.' : 'Playing the remaining ticks.'}</p>
                </>
              ) : (
                <Outcome battle={engine} winnerName={winnerName} />
              )}
            </div>
            {permissions.canManage(engine.ownerId) && <BattleControls battle={engine} {...control} />}
          </aside>
        </BattleHeader>

        <BattleStage
          battle={battle}
          spectator={spectator}
          engineTick={engine.currentTick}
          connection={connection}
          view={displayView}
          replaying={replaying}
          decisions={decisions}
          decisionMessage={decisionMessage}
          participantNames={participantNames}
          onExitReplay={() => setReplaying(false)}
        />
        {showInspector && inspectorSize === 'hidden' && (
          <button
            ref={inspectorRail}
            className="inspector-rail"
            type="button"
            aria-label="Show inspector"
            onClick={() => setInspectorSize('normal')}
          >
            <span aria-hidden="true">‹</span> INSPECTOR
          </button>
        )}
        {showInspector && (
          <BattleInspector
            key={`${id}:${battle.attempt}`}
            battle={battle}
            decisions={decisions}
            decisionMessage={decisionMessage}
            size={inspectorSize}
            onResize={setInspectorSize}
            events={{
              battleAttempt: battle.attempt,
              selectedAttempt,
              setSelectedAttempt,
              participantNames,
              events:
                spectator.behind && selectedAttempt === battle.attempt
                  ? events.filter(e => e.tick <= battle.currentTick)
                  : events,
              eventCursor,
              eventHasMore,
              eventState,
              eventMessage,
              loadEventPage,
            }}
          />
        )}
      </div>

      {!displayView && <BattleStatistics battle={battle} participantNames={participantNames} />}
    </>
  )
}

// Fullscreen hides the page header, so keep the source of the displayed
// snapshot visible beside the 3D controls.
function worldStatus(battle: BattleRun, connection: ConnectionState) {
  if (connection === 'error') return 'disconnected'
  if (connection === 'reconnecting' || connection === 'connecting') return connection
  if (battle.paused) return 'paused'
  return battle.status === 'running' ? 'live' : battle.status
}

// The replay replaces the live stage only after settlement. A covered map
// stays inert and focus follows the Show map / Show results control.
function BattleStage({
  battle,
  spectator,
  engineTick,
  connection,
  view,
  replaying,
  decisions,
  decisionMessage,
  participantNames,
  onExitReplay,
}: Readonly<{
  battle: BattleRun
  spectator: Spectator
  engineTick: number
  connection: ConnectionState
  view: { map: BattleMap; state: BattleRun['state'] } | null
  replaying: boolean
  decisions: DecisionHistory[]
  decisionMessage: string
  participantNames: Map<string, string>
  onExitReplay: () => void
}>) {
  const display = useBattleView()
  // Keep a spectator's 3D view visible for the final collapse. The default
  // tactical view and exiting a replay open on the after-action results.
  const [resultsShown, setResultsShown] = useState(true)
  useEffect(() => {
    if (!battle.result) setResultsShown(display.mode !== '3d')
  }, [battle.result, display.mode])
  const toggled = useRef(false)
  const viewMap = useRef<HTMLButtonElement>(null)
  const showResults = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (toggled.current) (resultsShown ? viewMap : showResults).current?.focus()
  }, [resultsShown])
  const toggleResults = (shown: boolean) => {
    toggled.current = true
    setResultsShown(shown)
  }

  if (replaying && view) {
    const exitReplay = () => {
      toggled.current = false
      setResultsShown(true)
      display.setMode('2d')
      onExitReplay()
    }
    return (
      <BattleReplay
        battle={battle}
        map={view.map}
        decisions={decisions}
        decisionMessage={decisionMessage}
        participantNames={participantNames}
        onExit={exitReplay}
      />
    )
  }
  const overlay = !!battle.result && resultsShown
  const liveStatus = worldStatus(battle, connection)
  const moving = liveStatus === 'live' || liveStatus === 'completed'
  const duration = spectator.frameInterval ?? battlePollMilliseconds
  const controls =
    battle.status === 'running' ? (
      <SpectatorControls
        spectator={spectator}
        engineTick={engineTick}
        onExit={() => {
          if (spectator.draining) toggleResults(true)
          spectator.toggle()
        }}
      />
    ) : null
  return (
    <>
      <FactionSummaries battle={battle} decisions={decisions} decisionMessage={decisionMessage} />
      {view && (
        <div className={`battle-map-column${overlay ? ' battle-map-column--results' : ''}`}>
          <Battlefield
            liveStatus={spectator.active && liveStatus === 'live' ? 'smooth' : liveStatus}
            map={view.map}
            state={view.state}
            names={participantNames}
            view={display}
            duration={moving ? duration : 0}
            revision={spectator.revision}
            final={battle.status === 'completed'}
            covered={overlay}
            contestedTerritory={battle.contestedTerritory}
            actions={
              battle.result && !overlay ? (
                <button
                  ref={showResults}
                  className="map-toolbar__results"
                  type="button"
                  onClick={() => toggleResults(true)}
                >
                  Show results
                </button>
              ) : (
                controls
              )
            }
          />
          {overlay && (
            <BattleStatistics
              battle={battle}
              participantNames={participantNames}
              onShowMap={() => toggleResults(false)}
              showMapRef={viewMap}
            />
          )}
        </div>
      )}
    </>
  )
}
