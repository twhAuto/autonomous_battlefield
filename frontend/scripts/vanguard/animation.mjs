import { AnimationClip, Euler, Quaternion, QuaternionKeyframeTrack, VectorKeyframeTrack } from 'three'

const cycle = Math.PI * 2
const smooth = t => t * t * (3 - 2*t)
const clamp = n => Math.min(1, Math.max(0, n))

// The replay covers sqrt(3) world units per hex. Match the stance phase to
// that distance, then solve the two leg segments for the moving ankle.
function stride(phase, running, drop) {
  const stance = running ? .31 : .38
  const swing = clamp((phase - stance) / (1 - stance))
  const offset = phase < stance ? stance / 2 - phase : (smooth(swing) - .5) * stance
  const forward = offset * Math.sqrt(3) / .8
  const lift = Math.sin(swing * Math.PI) * (running ? .31 : .17)
  const down = .822 - drop - lift
  const length = Math.hypot(down, forward)
  const bend = Math.acos(clamp(length / .822))
  const thigh = -Math.atan2(forward, down) - bend
  return [thigh, bend * 2, -thigh - bend * 2 + lift * 1.7]
}

export function pose(clip, t) {
  const run = clip === 'Run'
  const moving = run || clip === 'Walk'
  const falling = clip === 'Death'
  const fall = falling ? smooth(clamp((t - .17) / .78)) : 0
  const strike = clip === 'Combat' ? Math.sin(Math.PI * t) ** 2 : 0
  const turn = -strike * Math.cos(2 * Math.PI * (t - .08))
  const breath = Math.sin(cycle * t)
  const stridePhase = Math.cos(cycle * (t + .065))
  const swing = moving ? stridePhase : 0
  const drop = moving ? .036 + .088 * stridePhase ** 2 : .02 + .055*strike
  const hips = [swing*.019, .94 - drop - .705*fall, .115*strike + .31*fall]
  const rotations = {
    Hips: [fall*1.56, -.09*swing + .17*turn, -.018*fall],
    Chest: [.04 + (run ? .18 : 0) + .15*strike + .02*breath - .08*fall, .23*swing + .54*turn, .03*swing],
    Head: [-.04 - (run ? .14 : 0) - .13*strike, -.15*swing - .62*turn + .06*breath, -.28*fall],
    Mantle: [(run ? .54 : moving ? .25 : .075) + breath*.055 - .17*fall, -.15*swing, .06*breath],
  }
  for (const s of [-1, 1]) {
    const phase = (t + (s === 1 ? 0 : .5)) % 1
    const leg = moving ? stride(phase, run, drop) : [
      -.19 + s*.07 - strike*(.32 + s*.24) - .31*fall,
      .38 + .33*strike + .48*fall,
      -.19 - s*.07 + .24*s*strike,
    ]
    rotations['Thigh'+s] = [leg[0], 0, s*(.065+.1*strike)]
    rotations['Knee'+s] = [leg[1], 0, 0]
    rotations['Foot'+s] = [leg[2], s*.1, 0]
    const reach = s === -1 ? .85*strike + .34*turn : .24*strike - .1*turn
    rotations['Arm'+s] = [
      s*swing*(run ? .32 : .2) - reach + .18*fall + .02*breath,
      s*.1, s*(.13 + .19*strike + .85*fall),
    ]
    const bend = s === 1 ? 1.15 : .89
    rotations['Elbow'+s] = [-bend - .16*s*swing + .37*reach + (bend-.43)*fall, -s*.12, 0]
    rotations['Hand'+s] = [.06, 0, .13*s*strike]
  }
  const arc = strike * Math.sin(cycle * (t - .48))
  const props = {
    Sword: [.72 + .12*swing + .52*strike + 1.02*arc + .84*fall,
      .08 + .16*turn - .7*fall, .47 + .045*breath - .33*strike - .44*arc - .45*fall],
    Shield: [-.12 + .1*swing + .1*strike - 1.45*fall, .5 + .14*swing + .22*turn, -.09 + .21*strike],
  }
  return { hips, rotations, props }
}

const rotation = angles => new Quaternion().setFromEuler(new Euler(...angles, 'YXZ'))

// Bake the art-directed prop orientations into the hand's local space.
// Their origins stay fixed to each palm through every pose.
function propRotation({ rotations, props }, name) {
  const side = name === 'Sword' || name === 'RightItem' ? -1 : 1
  const hand = new Quaternion()
  for (const bone of ['Hips', 'Chest', 'Arm'+side, 'Elbow'+side, 'Hand'+side]) {
    hand.multiply(rotation(rotations[bone]))
  }
  const target = rotation(props[name])
  if (name === 'Sword') target.multiply(rotation([0, .68, 0]))
  return hand.invert().multiply(target)
}

function clip(name, sample) {
  const times = Array.from({ length: 33 }, (_, i) => i / 32)
  const poses = times.map(t => sample(name, t))
  const tracks = [new VectorKeyframeTrack('Hips.position', times, poses.flatMap(p => p.hips))]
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
