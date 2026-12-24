import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import type { BattleMap, BattleState } from '../api/battles'
import { typeLabel } from '../presentation/entities'
import { factionColors } from '../presentation/factions'
import { living } from '../world/frame'
import type { createWorld } from '../world/scene'
import { lighting, modelUrls, type LightingId, type UnitDetail } from '../world/settings'
import type { ModelStatus } from '../world/models'

interface Props {
  map: BattleMap
  names: Map<string, string>
  state?: BattleState
  duration: number
  final: boolean
  actions?: ReactNode
  covered?: boolean
  seekVersion: number
  lightingId: LightingId
  onLighting: (id: LightingId) => void
  detail: UnitDetail
  onDetail: (detail: UnitDetail) => void
  onReady: () => void
  onFailure: () => void
}

// Live polls return fresh objects, even for an unchanged battlefield. Only
// changes to rendered geography or faction identities require a new WebGL scene.
export function BattleWorld(props: Readonly<Props>) {
  const { map, names } = props
  const key = JSON.stringify([
    map.width,
    map.height,
    map.rows,
    map.castleSpawns,
    [...names.keys()].sort((a, b) => a.localeCompare(b)),
  ])
  return <WorldPanel key={key} {...props} />
}

function WorldPanel({
  map,
  names,
  state,
  duration,
  final,
  seekVersion,
  lightingId,
  onLighting,
  detail,
  onDetail,
  onReady,
  onFailure,
  actions,
  covered,
}: Readonly<Props>) {
  const [source] = useState(() => ({ map, colors: factionColors(names.keys()) }))
  const panel = useRef<HTMLElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const labels = useRef<HTMLDivElement>(null)
  const [world, setWorld] = useState<ReturnType<typeof createWorld>>()
  const [markers, setMarkers] = useState(true)
  const [model, setModel] = useState<ModelStatus>()

  // The SVG view stays available during the lazy load. Cancelling it (including
  // leaving the view) prevents a late module response from creating a context.
  useEffect(() => {
    let cancelled = false
    let instance: ReturnType<typeof createWorld> | undefined
    void import('../world/scene')
      .then(({ createWorld }) => {
        if (cancelled) return
        instance = createWorld(canvas.current!, labels.current!, source.map, source.colors, onFailure, setModel)
        setWorld(instance)
        onReady()
      })
      .catch(() => {
        if (!cancelled) onFailure()
      })
    return () => {
      cancelled = true
      instance?.dispose()
    }
  }, [source, onFailure, onReady])

  useLayoutEffect(() => {
    world?.setLighting(lightingId)
  }, [world, lightingId])
  useLayoutEffect(() => {
    world?.setDetail(detail)
  }, [world, detail])
  useLayoutEffect(() => {
    if (markers) world?.refreshMarkers()
  }, [world, markers])
  useLayoutEffect(() => {
    world?.show(state && { state, duration, seekVersion, final })
  }, [world, state, duration, seekVersion, final])
  useLayoutEffect(() => {
    if (covered && document.fullscreenElement === panel.current) void document.exitFullscreen()
  }, [covered])

  return (
    <section
      ref={panel}
      inert={covered}
      className="map-panel replay-world"
      aria-label="3D battlefield"
      hidden={!world || !state}
    >
      <div className="map-toolbar">
        {actions}
        <span>3D BATTLEFIELD · TICK {state?.tick}</span>
        <select
          aria-label="Lighting"
          value={lightingId}
          onChange={event => onLighting(event.target.value as LightingId)}
        >
          {Object.entries(lighting).map(([id, preset]) => (
            <option key={id} value={id}>
              {preset.label}
            </option>
          ))}
        </select>
        <select aria-label="Unit detail" value={detail} onChange={event => onDetail(event.target.value as UnitDetail)}>
          <option value="high">High</option>
          <option value="low">Low</option>
        </select>
        <div className="map-zoom-controls">
          <button type="button" aria-pressed={markers} onClick={() => setMarkers(!markers)}>
            Markers
          </button>
          <button type="button" aria-label="Zoom out" onClick={() => world?.zoom(0.8)}>
            −
          </button>
          <button type="button" aria-label="Zoom in" onClick={() => world?.zoom(1.25)}>
            +
          </button>
          <button type="button" onClick={() => world?.ground()}>
            Ground view
          </button>
          <button type="button" onClick={() => world?.fit()}>
            Fit battlefield
          </button>
        </div>
      </div>
      <div className="map-viewport replay-world__viewport">
        <canvas ref={canvas} tabIndex={0} aria-label="Battlefield camera" aria-describedby="camera-help" />
        <div ref={labels} className="replay-world__labels" hidden={!markers}>
          {state &&
            living(state).map(entity => {
              const name = typeLabel(entity.type)
              const label = `${names.get(entity.factionId)} · ${name} · HP ${entity.health}/${entity.maxHealth} · (${entity.position.x}, ${entity.position.y})`
              const placeholder = entity.type !== 'castle' && !modelUrls.has(entity.type)
              return (
                <span key={entity.id} className="replay-piece" role="img" aria-label={label} title={label}>
                  {placeholder && (
                    <span
                      data-short={name
                        .split(' ')
                        .map(word => word[0])
                        .join('')}
                    >
                      {name}
                    </span>
                  )}
                  <i>
                    <b style={{ width: `${(100 * entity.health) / entity.maxHealth}%` }} />
                  </i>
                </span>
              )
            })}
        </div>
      </div>
      <div id="camera-help" className="replay-world__help">
        {detail !== 'low' && model === 'loading' && <output>Loading 3D models…</output>}
        {detail !== 'low' && typeof model === 'object' && (
          <output>
            {model.failed.map(typeLabel).join(', ')} {model.failed.length === 1 ? 'model' : 'models'} unavailable. Using
            low detail.
          </output>
        )}
        <span>Pan · left drag or arrows</span>
        <span>Orbit · right drag or Shift + arrows</span>
        <span>Zoom · scroll or pinch</span>
      </div>
    </section>
  )
}
