// Store only the viewer's position. Frames always come from the current attempt.
export const playbackSpeeds = [0.5, 1, 2, 4] as const
export type PlaybackSpeed = (typeof playbackSpeeds)[number]

export interface PlaybackPosition {
  attempt: number
  tick: number
  paused: boolean
  speed: PlaybackSpeed
}

export function readPosition(key: string): PlaybackPosition | 'live' | undefined {
  try {
    const saved = sessionStorage.getItem(key)
    if (saved === 'live') return saved
    if (!saved) return
    const value = JSON.parse(saved)
    if (
      Number.isSafeInteger(value?.attempt) &&
      value.attempt > 0 &&
      Number.isSafeInteger(value.tick) &&
      value.tick >= 0 &&
      typeof value.paused === 'boolean' &&
      playbackSpeeds.includes(value.speed)
    )
      return value
  } catch {
    // A malformed entry or unavailable storage should not block the battlefield.
  }
}

export function savePosition(key: string, position: PlaybackPosition | 'live') {
  try {
    sessionStorage.setItem(key, position === 'live' ? position : JSON.stringify(position))
  } catch {
    // Playback still works in memory when the browser blocks session storage.
  }
}
