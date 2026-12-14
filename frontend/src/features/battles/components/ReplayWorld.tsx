import { useEffect, useLayoutEffect, useRef, useState } from 'react'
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
  finalTick: number
  seekVersion: number
  lightingId: LightingId
  onLighting: (id: LightingId) => void
  detail: UnitDetail
  onDetail: (detail: UnitDetail) => void
  onReady: () => void
  onFailure: () => void
}

export function ReplayWorld({ map, names, state, duration, finalTick, seekVersion, lightingId, onLighting, detail, onDetail,
  onReady, onFailure }: Readonly<Props>) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const labels = useRef<HTMLDivElement>(null)
  const [world, setWorld] = useState<ReturnType<typeof createWorld>>()
  const [markers, setMarkers] = useState(true)
  const [model, setModel] = useState<ModelStatus>()

  // The SVG view stays available during the lazy load. Cancelling it (including
  // leaving replay) prevents a late module response from creating a context.
  useEffect(() => {
    let cancelled = false
    let instance: ReturnType<typeof createWorld> | undefined
    void import('../world/scene').then(({ createWorld }) => {
      if (cancelled) return
      instance = createWorld(canvas.current!, labels.current!, map, factionColors(names.keys()), onFailure, setModel)
      setWorld(instance)
      onReady()
    }).catch(() => { if (!cancelled) onFailure() })
    return () => { cancelled = true; instance?.dispose() }
  }, [map, names, onFailure, onReady])

  useLayoutEffect(() => { world?.setLighting(lightingId) }, [world, lightingId])
  useLayoutEffect(() => { world?.setDetail(detail) }, [world, detail])
  useLayoutEffect(() => { if (markers) world?.refreshMarkers() }, [world, markers])
  useLayoutEffect(() => {
    world?.show(state && { state, duration, seekVersion, final: state.tick === finalTick })
  }, [world, state, duration, seekVersion, finalTick])

  return (
    <section className="map-panel replay-world" aria-label="3D battlefield" hidden={!world || !state}>
      <div className="map-toolbar">
        <span>3D BATTLEFIELD · TICK {state?.tick}</span>
        <select aria-label="Lighting" value={lightingId} onChange={event => onLighting(event.target.value as LightingId)}>
          {Object.entries(lighting).map(([id, preset]) => <option key={id} value={id}>{preset.label}</option>)}
        </select>
        <select aria-label="Unit detail" value={detail} onChange={event => onDetail(event.target.value as UnitDetail)}>
          <option value="high">High</option>
          <option value="low">Low</option>
        </select>
        <div className="map-zoom-controls">
          <button type="button" aria-pressed={markers} onClick={() => setMarkers(!markers)}>Markers</button>
          <button type="button" aria-label="Zoom out" onClick={() => world?.zoom(.8)}>−</button>
          <button type="button" aria-label="Zoom in" onClick={() => world?.zoom(1.25)}>+</button>
          <button type="button" onClick={() => world?.ground()}>Ground view</button>
          <button type="button" onClick={() => world?.fit()}>Fit battlefield</button>
        </div>
      </div>
      <div className="map-viewport replay-world__viewport">
        <canvas ref={canvas} tabIndex={0} aria-label="Battlefield camera" aria-describedby="camera-help" />
        <div ref={labels} className="replay-world__labels" hidden={!markers}>
          {state && living(state).map(entity => {
            const name = typeLabel(entity.type)
            const label = `${names.get(entity.factionId)} · ${name} · HP ${entity.health}/${entity.maxHealth} · (${entity.position.x}, ${entity.position.y})`
            const placeholder = entity.type !== 'castle' && !modelUrls.has(entity.type)
            return <span key={entity.id} className="replay-piece" role="img" aria-label={label} title={label}>
              {placeholder && <span data-short={name.split(' ').map(word => word[0]).join('')}>{name}</span>}
              <i><b style={{ width: `${100 * entity.health / entity.maxHealth}%` }} /></i>
            </span>
          })}
        </div>
      </div>
      <div id="camera-help" className="replay-world__help">
        {detail !== 'low' && model === 'loading' && <output>Loading 3D models…</output>}
        {detail !== 'low' && typeof model === 'object' && <output>
          {model.failed.map(typeLabel).join(', ')} {model.failed.length === 1 ? 'model' : 'models'} unavailable. Using low detail.
        </output>}
        <span>Orbit · drag or Shift + arrows</span>
        <span>Pan · right drag or arrows</span>
        <span>Zoom · scroll or pinch</span>
      </div>
    </section>
  )
}
