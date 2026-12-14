import { AnimationClip, Euler, Quaternion, QuaternionKeyframeTrack, VectorKeyframeTrack } from 'three'

import timing from '../../src/features/battles/world/shotTiming.json' with { type: 'json' }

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

const ramp = (t,a,b) => smooth(clamp((t-a)/(b-a)))

// The ankles are fixed in character space throughout the swing. Solve the
// two leg segments for the current pelvis height, then undo the accumulated
// rotation at each ankle so the entire sole stays planted.
function planted(s, drop) {
  const a = .407, b = .415
  const down = .822-drop, side = s*.055, z = s*.114
  const roll = Math.atan2(side,down)
  const knee = Math.acos(clamp((down*down+side*side+z*z-a*a-b*b)/(2*a*b)))
  const pitch = -Math.atan2(z,Math.hypot(down,side)) - Math.atan2(b*Math.sin(knee),a+b*Math.cos(knee))
  const angles = q => {
    const e = new Euler().setFromQuaternion(q,'YXZ')
    return [e.x,e.y,e.z]
  }
  const thigh = new Quaternion().setFromEuler(new Euler(pitch,0,roll,'ZXY'))
  const ankle = thigh.clone().multiply(rotation([knee,0,0])).invert().multiply(rotation([0,s*.11,0]))
  return [angles(thigh), [knee,0,0], angles(ankle)]
}

// Wind-up, quick contact, a short hold and a slower return. The prop, cape
// and shoulders finish at different times for a visible follow-through.
export function swingPose(t) {
  const hit = timing.melee
  const anticipation = ramp(t,0,.34) * (1-ramp(t,.35,hit))
  const drive = ramp(t,.34,hit) * (1-ramp(t,hit+.065,1))
  const sweep = ramp(t,hit-.027,hit+.173) * (1-ramp(t,.68,1))
  const settle = ramp(t,hit,hit+.115) * (1-ramp(t,.72,1))
  return { anticipation, drive, sweep, settle }
}

export function pose(clip, t) {
  const run = clip === 'Run'
  const moving = run || clip === 'Walk'
  const fall = clip === 'Death' ? ramp(t,.17,.95) : 0
  const action = swingPose(clip === 'Combat' ? t : 0)
  const { anticipation, drive, sweep, settle } = action
  const turn = -.51*anticipation + .59*drive + .103*sweep
  const breath = Math.sin(cycle*t)
  const stridePhase = Math.cos(cycle*(t+.065))
  const swing = moving ? stridePhase : 0
  const drop = moving ? .036 + .088*stridePhase**2 : .024 + .028*anticipation + .041*drive + .015*settle
  const hips = [swing*.019, .94-drop-.705*fall, .31*fall]
  const rotations = {
    Hips: [fall*1.56, -.09*swing, -.018*fall],
    Chest: [.04 + (run ? .18 : 0) - .102*anticipation + .33*drive + .044*settle + .026*breath - .08*fall,
      .23*swing + turn, .03*swing + .084*anticipation - .095*sweep],
    Head: [-.04 - (run ? .14 : 0) - .142*drive + .066*anticipation,
      -.15*swing - .79*turn + .058*breath, -.28*fall + .05*sweep],
    Mantle: [(run ? .54 : moving ? .25 : .075) + .055*breath + .19*settle - .17*fall,
      -.15*swing - .31*drive + .15*settle, .06*breath + .072*sweep],
  }
  for (const s of [-1, 1]) {
    const phase = (t + (s === 1 ? 0 : .5)) % 1
    const [thigh,knee,foot] = planted(s,drop)
    if (moving) {
      const leg = stride(phase,run,drop)
      rotations['Thigh'+s] = [leg[0],0,s*.065]
      rotations['Knee'+s] = [leg[1],0,0]
      rotations['Foot'+s] = [leg[2],s*.1,0]
    } else {
      rotations['Thigh'+s] = [thigh[0]-.31*fall,thigh[1],thigh[2]]
      rotations['Knee'+s] = [knee[0]+.48*fall,0,0]
      rotations['Foot'+s] = foot
    }
    const right = s === -1
    const reach = right ? .52*anticipation + 1.57*drive - .14*settle : .39*anticipation + .36*drive
    const spread = right ? .83*anticipation + .062*drive - .21*sweep : .18*anticipation + .21*drive
    rotations['Arm'+s] = [
      s*swing*(run ? .41 : .24) - reach + .18*fall + .018*breath,
      s*.1 + (right ? -.49*anticipation - .47*drive + .17*sweep : -.46*drive), s*(.13 + spread + .85*fall),
    ]
    const bend = right ? .89 : 1.15
    const elbow = right ? -.91*anticipation + .73*drive - .37*settle : -.12*anticipation
    rotations['Elbow'+s] = [-bend - .16*s*swing + elbow + (bend-.43)*fall, -s*.12, 0]
    rotations['Hand'+s] = [.06-.14*anticipation, .13*s*sweep, .18*s*drive]
  }
  const props = {
    Sword: [.72+.12*swing-1.28*anticipation+.94*drive+.24*settle+.84*fall,
      .08-.47*anticipation-.17*drive+.35*sweep-.7*fall, .47+.045*breath+.35*anticipation-.45*drive-.76*sweep-.45*fall],
    Shield: [-.12+.1*swing+.12*drive-1.45*fall, .5+.14*swing-.32*anticipation+.49*drive, -.09+.18*drive],
  }
  return { hips, rotations, props, action }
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
