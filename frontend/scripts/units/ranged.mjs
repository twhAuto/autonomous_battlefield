// Bake the hand poses and prop animation into the same time span as a replay tick.
import { Euler, InterpolateDiscrete, Quaternion, Vector3, VectorKeyframeTrack } from 'three'
import timing from '../../src/features/battles/world/shotTiming.json' with { type: 'json' }

const { release } = timing
const ramp = (t, start, end) => {
  const p = Math.max(0, Math.min(1, (t - start) / (end - start)))
  return p * p * (3 - 2 * p)
}
const draw = t => ramp(t, 0.13, release - 0.04) * (1 - ramp(t, release - 0.035, release + 0.03125))
const recoil = t => ramp(t, release, release + 0.0625) * (1 - ramp(t, release + 0.0625, 0.73))
const orientation = angles => new Quaternion().setFromEuler(new Euler(...angles, 'YXZ'))

// A two-bone solve keeps each palm on its animated contact point. The elbow
// pole distinguishes the two arms, including when the hands cross the torso.
function reach(p, side, goal, weight, raised) {
  const q = p.rotations
  const pelvis = orientation(q.Hips)
  const torso = pelvis.clone().multiply(orientation(q.Chest))
  const shoulder = new Vector3(0.252 * side, 0.388, 0)
    .applyQuaternion(torso)
    .add(new Vector3(0, 0.105, 0).applyQuaternion(pelvis))
    .add(new Vector3(...p.hips))
  const delta = new Vector3(...goal).sub(shoulder).applyQuaternion(torso.clone().invert())
  const upper = new Vector3(0.046 * side, -0.311, -0.018)
  const lower = new Vector3(0, -0.304, 0.097)
  const d = Math.min(delta.length(), upper.length() + lower.length() - 0.002)
  const axis = delta.normalize()
  const length = (upper.lengthSq() - lower.lengthSq() + d * d) / (2 * d)
  const pole = new Vector3(side, raised ? -0.18 : -1, -0.54).projectOnPlane(axis).normalize()
  const elbow = axis
    .clone()
    .multiplyScalar(length)
    .addScaledVector(pole, Math.sqrt(upper.lengthSq() - length * length))
  const arm = new Quaternion().setFromUnitVectors(upper.normalize(), elbow.clone().normalize())
  const wrist = axis.multiplyScalar(d).sub(elbow).normalize().applyQuaternion(arm.clone().invert())
  const bend = new Quaternion().setFromUnitVectors(lower.normalize(), wrist)
  for (const [name, target] of [
    ['Arm', arm],
    ['Elbow', bend],
    ['Hand', new Quaternion()],
  ]) {
    const joint = name + side
    const e = new Euler().setFromQuaternion(orientation(q[joint]).slerp(target, weight), 'YXZ')
    q[joint] = [e.x, e.y, e.z]
  }
}

export function rangedPose(p, type, t) {
  const ranger = type === 'ranger'
  const gunner = type === 'gunner'
  const raise = ramp(t, 0, 0.21) * (1 - ramp(t, 0.61, 1))
  const pull = draw(t)
  const kick = recoil(t)
  const yaw = (ranger ? 0.77 : 0.3) * raise
  p.rotations.Chest = [0.04 - 0.12 * kick, yaw, 0]
  p.rotations.Head = [-0.04, -yaw, 0]
  const z = ranger ? 0.697 : 0.32 - 0.083 * kick
  const y = ranger ? 1.425 : 1.34 + 0.052 * kick
  const pitch = ranger ? 0 : Math.PI / 2 - 0.064 - 0.157 * kick
  const rest = p.props.RightItem
  p.props.RightItem = [rest[0] * (1 - raise) + pitch * raise, 0, rest[2] * (1 - raise)]
  reach(p, -1, [-0.1, y, z], raise, false)
  const other = ranger
    ? [-0.044 + 0.19 * kick, y, z - 0.23 - 0.312 * pull]
    : [-0.06, y - 0.04, z + (gunner ? 0.209 : 0.165)]
  reach(p, 1, other, raise, ranger)
}

// The central string vertices follow this bone while the ends stay on the bow.
export function bowTracks(clip) {
  const times = Array.from({ length: 33 }, (_, i) => i / 32)
  const combat = clip.name === 'Combat'
  clip.tracks.push(
    new VectorKeyframeTrack(
      'Draw.position',
      times,
      times.flatMap(t => [0, 0, combat ? -0.312 * draw(t) : 0]),
    ),
  )
  clip.tracks.push(
    new VectorKeyframeTrack(
      'Arrow.scale',
      times,
      times.flatMap(t => {
        const scale = combat && t < release ? ramp(t, 0.04, 0.185) : 0.0001
        return [scale, scale, scale]
      }),
      InterpolateDiscrete,
    ),
  )
}

export function siegeAction(type, t) {
  if (type === 'cannon') return recoil(t)
  if (type === 'catapult') return ramp(t, 0.19, release) * (1 - ramp(t, 0.54, 0.94))
  return Math.sin(Math.PI * t) ** 2
}

export function payloadTrack(times, combat) {
  return new VectorKeyframeTrack(
    'Payload.scale',
    times,
    times.flatMap(t => {
      const scale = combat && t >= release ? 0.0001 : 1
      return [scale, scale, scale]
    }),
    InterpolateDiscrete,
  )
}
