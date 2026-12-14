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

function pose(clip, t) {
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
    const reach = s === -1 ? .97*strike + .51*turn : .51*strike - .24*turn
    rotations['Arm'+s] = [
      .12 + s*swing*(run ? .83 : .55) - reach + .04*fall + .02*breath,
      s*.1, s*(.09 + .23*strike + .81*fall),
    ]
    rotations['Elbow'+s] = [-.43 - (run ? .58 : 0) - .17*s*swing - .72*strike + .75*reach, -s*(.18 + .25*strike), 0]
    rotations['Hand'+s] = [.09, 0, .13*s*strike]
  }
  return { hips, rotations }
}

function clip(name) {
  const times = Array.from({ length: 33 }, (_, i) => i / 32)
  const poses = times.map(t => pose(name, t))
  const tracks = [new VectorKeyframeTrack('Hips.position', times, poses.flatMap(p => p.hips))]
  for (const joint of Object.keys(poses[0].rotations)) {
    const values = poses.flatMap(p => new Quaternion().setFromEuler(new Euler(...p.rotations[joint], 'YXZ')).toArray())
    tracks.push(new QuaternionKeyframeTrack(joint + '.quaternion', times, values))
  }
  return new AnimationClip(name, 1, tracks).optimize()
}

export const animations = ['Idle', 'Walk', 'Run', 'Combat', 'Death'].map(clip)
