import { AnimationClip, Euler, Quaternion, QuaternionKeyframeTrack, VectorKeyframeTrack } from 'three'

import timing from '../../src/features/battles/world/shotTiming.json' with { type: 'json' }

const cycle = Math.PI * 2
const smooth = t => t * t * (3 - 2 * t)
const clamp = n => Math.min(1, Math.max(0, n))

// The replay covers sqrt(3) world units per hex. Match the stance phase to
// that distance, then solve the two leg segments for the moving ankle.
function stride(phase, running, drop) {
  const stance = running ? 0.31 : 0.38
  const swing = clamp((phase - stance) / (1 - stance))
  const offset = phase < stance ? stance / 2 - phase : (smooth(swing) - 0.5) * stance
  const forward = (offset * Math.sqrt(3)) / 0.8
  const lift = Math.sin(swing * Math.PI) * (running ? 0.31 : 0.17)
  const down = 0.822 - drop - lift
  const length = Math.hypot(down, forward)
  const bend = Math.acos(clamp(length / 0.822))
  const thigh = -Math.atan2(forward, down) - bend
  return [thigh, bend * 2, -thigh - bend * 2 + lift * 1.7]
}

const ramp = (t, a, b) => smooth(clamp((t - a) / (b - a)))

// The ankles are fixed in character space throughout the swing. Solve the
// two leg segments for the current pelvis height, then undo the accumulated
// rotation at each ankle so the entire sole stays planted.
function planted(s, drop) {
  const a = 0.407,
    b = 0.415
  const down = 0.822 - drop,
    side = s * 0.055,
    z = s * 0.114
  const roll = Math.atan2(side, down)
  const knee = Math.acos(clamp((down * down + side * side + z * z - a * a - b * b) / (2 * a * b)))
  const pitch = -Math.atan2(z, Math.hypot(down, side)) - Math.atan2(b * Math.sin(knee), a + b * Math.cos(knee))
  const angles = q => {
    const e = new Euler().setFromQuaternion(q, 'YXZ')
    return [e.x, e.y, e.z]
  }
  const thigh = new Quaternion().setFromEuler(new Euler(pitch, 0, roll, 'ZXY'))
  const ankle = thigh
    .clone()
    .multiply(rotation([knee, 0, 0]))
    .invert()
    .multiply(rotation([0, s * 0.11, 0]))
  return [angles(thigh), [knee, 0, 0], angles(ankle)]
}

// Wind-up, quick contact, a short hold and a slower return. The prop, cape
// and shoulders finish at different times for a visible follow-through.
export function swingPose(t) {
  const hit = timing.melee
  const anticipation = ramp(t, 0, 0.34) * (1 - ramp(t, 0.35, hit))
  const drive = ramp(t, 0.34, hit) * (1 - ramp(t, hit + 0.065, 1))
  const sweep = ramp(t, hit - 0.027, hit + 0.173) * (1 - ramp(t, 0.68, 1))
  const settle = ramp(t, hit, hit + 0.115) * (1 - ramp(t, 0.72, 1))
  return { anticipation, drive, sweep, settle }
}

export function pose(clip, t) {
  const run = clip === 'Run'
  const moving = run || clip === 'Walk'
  const fall = clip === 'Death' ? ramp(t, 0.17, 0.95) : 0
  const action = swingPose(clip === 'Combat' ? t : 0)
  const { anticipation, drive, sweep, settle } = action
  const turn = -0.51 * anticipation + 0.59 * drive + 0.103 * sweep
  const breath = Math.sin(cycle * t)
  const stridePhase = Math.cos(cycle * (t + 0.065))
  const swing = moving ? stridePhase : 0
  const drop = moving ? 0.036 + 0.088 * stridePhase ** 2 : 0.024 + 0.028 * anticipation + 0.041 * drive + 0.015 * settle
  const hips = [swing * 0.019, 0.94 - drop - 0.705 * fall, 0.31 * fall]
  const rotations = {
    Hips: [fall * 1.56, -0.09 * swing, -0.018 * fall],
    Chest: [
      0.04 + (run ? 0.18 : 0) - 0.102 * anticipation + 0.33 * drive + 0.044 * settle + 0.026 * breath - 0.08 * fall,
      0.23 * swing + turn,
      0.03 * swing + 0.084 * anticipation - 0.095 * sweep,
    ],
    Head: [
      -0.04 - (run ? 0.14 : 0) - 0.142 * drive + 0.066 * anticipation,
      -0.15 * swing - 0.79 * turn + 0.058 * breath,
      -0.28 * fall + 0.05 * sweep,
    ],
    Mantle: [
      (run ? 0.54 : moving ? 0.25 : 0.075) + 0.055 * breath + 0.19 * settle - 0.17 * fall,
      -0.15 * swing - 0.31 * drive + 0.15 * settle,
      0.06 * breath + 0.072 * sweep,
    ],
  }
  for (const s of [-1, 1]) {
    const phase = (t + (s === 1 ? 0 : 0.5)) % 1
    const [thigh, knee, foot] = planted(s, drop)
    if (moving) {
      const leg = stride(phase, run, drop)
      rotations['Thigh' + s] = [leg[0], 0, s * 0.065]
      rotations['Knee' + s] = [leg[1], 0, 0]
      rotations['Foot' + s] = [leg[2], s * 0.1, 0]
    } else {
      rotations['Thigh' + s] = [thigh[0] - 0.31 * fall, thigh[1], thigh[2]]
      rotations['Knee' + s] = [knee[0] + 0.48 * fall, 0, 0]
      rotations['Foot' + s] = foot
    }
    const right = s === -1
    const reach = right ? 0.52 * anticipation + 1.57 * drive - 0.14 * settle : 0.39 * anticipation + 0.36 * drive
    const spread = right ? 0.83 * anticipation + 0.062 * drive - 0.21 * sweep : 0.18 * anticipation + 0.21 * drive
    rotations['Arm' + s] = [
      s * swing * (run ? 0.41 : 0.24) - reach + 0.18 * fall + 0.018 * breath,
      s * 0.1 + (right ? -0.49 * anticipation - 0.47 * drive + 0.17 * sweep : -0.46 * drive),
      s * (0.13 + spread + 0.85 * fall),
    ]
    const bend = right ? 0.89 : 1.15
    const elbow = right ? -0.91 * anticipation + 0.73 * drive - 0.37 * settle : -0.12 * anticipation
    rotations['Elbow' + s] = [-bend - 0.16 * s * swing + elbow + (bend - 0.43) * fall, -s * 0.12, 0]
    rotations['Hand' + s] = [0.06 - 0.14 * anticipation, 0.13 * s * sweep, 0.18 * s * drive]
  }
  const props = {
    Sword: [
      0.72 + 0.12 * swing - 1.28 * anticipation + 0.94 * drive + 0.24 * settle + 0.84 * fall,
      0.08 - 0.47 * anticipation - 0.17 * drive + 0.35 * sweep - 0.7 * fall,
      0.47 + 0.045 * breath + 0.35 * anticipation - 0.45 * drive - 0.76 * sweep - 0.45 * fall,
    ],
    Shield: [
      -0.12 + 0.1 * swing + 0.12 * drive - 1.45 * fall,
      0.5 + 0.14 * swing - 0.32 * anticipation + 0.49 * drive,
      -0.09 + 0.18 * drive,
    ],
  }
  return { hips, rotations, props, action }
}

const rotation = angles => new Quaternion().setFromEuler(new Euler(...angles, 'YXZ'))

// Bake the art-directed prop orientations into the hand's local space.
// Their origins stay fixed to each palm through every pose.
function propRotation({ rotations, props }, name) {
  const side = name === 'Sword' || name === 'RightItem' ? -1 : 1
  const hand = new Quaternion()
  for (const bone of ['Hips', 'Chest', 'Arm' + side, 'Elbow' + side, 'Hand' + side]) {
    hand.multiply(rotation(rotations[bone]))
  }
  const target = rotation(props[name])
  if (name === 'Sword') target.multiply(rotation([0, 0.68, 0]))
  return hand.invert().multiply(target)
}

function clip(name, sample) {
  const times = Array.from({ length: 33 }, (_, i) => i / 32)
  const poses = times.map(t => sample(name, t))
  const tracks = [
    new VectorKeyframeTrack(
      'Hips.position',
      times,
      poses.flatMap(p => p.hips),
    ),
  ]
  for (const joint of Object.keys(poses[0].rotations)) {
    const values = poses.flatMap(p => rotation(p.rotations[joint]).toArray())
    tracks.push(new QuaternionKeyframeTrack(joint + '.quaternion', times, values))
  }
  for (const joint of Object.keys(poses[0].props)) {
    const values = poses.flatMap(p => propRotation(p, joint).toArray())
    tracks.push(new QuaternionKeyframeTrack(joint + '.quaternion', times, values))
  }
  return new AnimationClip(name, 1, tracks).optimize()
}

export function motionClips(sample) {
  return ['Idle', 'Walk', 'Run', 'Combat', 'Death'].map(name => clip(name, sample))
}

export const animations = motionClips(pose)
