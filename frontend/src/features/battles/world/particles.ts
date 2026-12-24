import type { Pose } from './frame'
import type { Miniatures } from './miniatures'
import { variation } from './terrain'

const tau = 2 * Math.PI

// Footprints stay on the recorded path when a fast unit turns a corner.
// Each puff has a fixed birth time, so redraws never spawn extra particles.
export function trail(m: Miniatures, pose: Pose, t: number) {
  if (!pose.steps || t >= 1) return
  const heavy = pose.entity.type.endsWith('cavalry') || pose.entity.type === 'battering_ram'
  const footstep = pose.gait === 'Run' ? 0.129 : 0.086
  const size = heavy ? 0.19 : footstep
  for (const step of pose.steps) {
    const age = (t - step.at) / 0.38
    if (age <= 0 || age >= 1) continue
    const r = size * Math.sin(Math.PI * age) * Math.min(1, (1 - t) * 8)
    m.at(step.x, step.z)
    m.put('dust', '#cfb78b', [age * 0.12, 0.041 + age * size, 0], [r * 1.4, r, r * 1.3])
  }
}

export function dustRing(m: Miniatures, t: number, scale: number) {
  if (t <= 0 || t >= 1) return
  for (let i = 0; i < 10; i++) {
    const angle = (tau * i) / 10
    const v = variation(i, 4)
    const d = scale * (0.44 + 0.58 * t + 0.16 * v)
    const r = scale * (0.13 + 0.198 * v) * Math.sin(Math.PI * t)
    m.put('dust', '#d9bd95', [d * Math.cos(angle), 0.08 + t * v * 0.61, d * Math.sin(angle)], [r * 1.4, r, r * 1.39])
  }
}

// A short burst at the recorded hit. Miss markers are handled separately.
export function impactParticles(m: Miniatures, t: number, siege: boolean) {
  if (t < 0 || t >= 1) return
  const size = siege ? 1.35 : 0.79
  for (let i = 0; i < (siege ? 11 : 6); i++) {
    const a = i * 2.4
    const d = size * (0.18 + 0.491 * t)
    const h = 0.77 + t * (1.84 * variation(i, 36) - 1.12 * t)
    const r = (1 - t) * 0.051
    m.put('spark', i % 2 ? '#ffeaba' : '#ffad36', [Math.cos(a) * d, h, Math.sin(a) * d], [r, r * 2.6, r], a, i)
  }
  if (siege) dustRing(m, t, 0.73)
}
