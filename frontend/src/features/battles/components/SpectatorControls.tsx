import type { Spectator } from '../hooks/useSmoothSpectator'

export function SpectatorControls({ spectator, engineTick }: Readonly<{ spectator: Spectator; engineTick: number }>) {
  if (!spectator.active) {
    return <>
      <button type="button" className="spectator-start" onClick={spectator.toggle}>Smooth Spectator</button>
      {spectator.failed && <output className="replay-controls__error">Smooth playback unavailable. Showing live updates.</output>}
    </>
  }
  return <div className="spectator-progress" role="group" aria-label="Smooth Spectator">
    <strong>Smooth Spectator</strong>
    <span>Viewing <b>{spectator.displayed?.currentTick}</b></span>
    <span>Engine <b>{engineTick}</b></span>
    {spectator.buffering && <small>Buffering…</small>}
    <button type="button" onClick={spectator.toggle}>Go live</button>
  </div>
}
