import type { Spectator } from '../hooks/useSmoothSpectator'

export function SpectatorControls({ spectator, engineTick }: Readonly<{ spectator: Spectator; engineTick: number }>) {
  // Joining buffered playback during a Normal battle leaves engine pacing alone.
  const label = spectator.displayed?.spectatorTickMs ? 'Forward Planning' : 'Buffered playback'
  if (!spectator.active) {
    return <>
      <button type="button" className="spectator-start" onClick={spectator.toggle}>{label}</button>
      {spectator.failed && <output className="replay-controls__error">Buffered playback unavailable. Showing live updates.</output>}
    </>
  }
  return <div className="spectator-progress" role="group" aria-label={label}>
    <strong>{label}</strong>
    <span>Viewing <b>{spectator.displayed?.currentTick}</b></span>
    <span>Engine <b>{engineTick}</b></span>
    {spectator.buffering && <small>Buffering…</small>}
    <button type="button" onClick={spectator.toggle}>Go live</button>
  </div>
}
