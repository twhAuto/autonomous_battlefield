import type { Spectator } from '../hooks/useSmoothSpectator'
import { playbackSpeeds, type PlaybackSpeed } from '../hooks/spectatorPosition'

export function SpectatorControls({
  spectator,
  engineTick,
  onExit,
}: Readonly<{
  spectator: Spectator
  engineTick: number
  onExit: () => void
}>) {
  // Joining buffered playback during a Normal battle leaves engine pacing alone.
  const label = spectator.displayed?.spectatorTickMs ? 'Forward Planning' : 'Buffered playback'
  if (!spectator.active) {
    return (
      <>
        <button type="button" className="spectator-start" onClick={spectator.toggle}>
          {label}
        </button>
        {spectator.failed && (
          <output className="replay-controls__error">Buffered playback unavailable. Showing live updates.</output>
        )}
      </>
    )
  }
  return (
    <fieldset className="spectator-progress" aria-label={label} data-paused={spectator.paused}>
      <strong>{label}</strong>
      <span>
        Viewing <b>{spectator.displayed?.currentTick}</b>
      </span>
      <span>
        Engine <b>{engineTick}</b>
      </span>
      {spectator.buffering && <small>Buffering…</small>}
      <div className="spectator-actions">
        <button
          type="button"
          onClick={spectator.togglePause}
          aria-label={spectator.paused ? 'Resume playback' : 'Pause playback'}
        >
          {spectator.paused ? 'Resume' : 'Pause'}
          <span> playback</span>
        </button>
        <select
          aria-label="Playback speed"
          value={spectator.speed}
          onChange={event => spectator.setSpeed(Number(event.target.value) as PlaybackSpeed)}
        >
          {playbackSpeeds.map(speed => (
            <option key={speed} value={speed}>
              {speed}×
            </option>
          ))}
        </select>
        <button type="button" onClick={onExit}>
          {spectator.exitLabel}
        </button>
      </div>
    </fieldset>
  )
}
