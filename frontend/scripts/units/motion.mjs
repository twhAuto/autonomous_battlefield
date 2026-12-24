import { VectorKeyframeTrack } from 'three'
import { pose, motionClips } from '../vanguard/animation.mjs'
import { bowTracks, rangedPose } from './ranged.mjs'
import { sides } from './rig.mjs'

function gearPose(type, motion, t, action) {
  const { anticipation, drive, sweep, settle } = action
  const strike = drive + 0.13 * settle
  const sway = motion === 'Run' || motion === 'Walk' ? 0.12 * Math.sin(2 * Math.PI * t) : 0
  const fall = motion === 'Death' ? (1 - Math.cos(Math.PI * t)) / 2 : 0
  const angle = {
    striker: 0.59 - 1.21 * anticipation + 1.06 * strike,
    pikeman: 0.16 - 0.26 * anticipation + 1.31 * drive,
    ranger: 0.08 - 0.16 * strike,
    herbalist: 0.16,
    scout: 1.19,
    engineer: 0.56 - 1.21 * anticipation + 1.03 * strike,
    crossbowman: 1.44,
    gunner: 1.08 + 0.42 * strike,
    raider_cavalry: 0.48 - 0.84 * anticipation + 1.07 * strike,
    heavy_cavalry: 0.54 - 0.32 * anticipation + 0.96 * drive,
  }[type]
  const props = { RightItem: [angle * (1 - fall) + 1.57 * fall + sway, -0.48 * fall, 0.16 + 0.24 * fall] }
  if (['striker', 'raider_cavalry', 'engineer'].includes(type)) {
    props.RightItem[1] += 0.48 * sweep - 0.42 * anticipation
    props.RightItem[2] += 0.44 * anticipation - 0.83 * sweep
  }
  if (type === 'striker') props.LeftItem = [0.45 + sway + 0.48 * strike + 1.09 * fall, 0.17, -0.51]
  if (type === 'herbalist') props.LeftItem = [0.09 + 1.48 * fall, 0, 0]
  if (type === 'pikeman' || type.endsWith('cavalry')) props.LeftItem = [-0.15 - 1.42 * fall, 0.42, -0.08]
  return props
}

export function personClips(type) {
  const clips = motionClips((motion, t) => {
    const shooting = motion === 'Combat' && ['ranger', 'crossbowman', 'gunner'].includes(type)
    const p = pose(shooting ? 'Idle' : motion, t)
    p.props = gearPose(type, motion, t, p.action)
    if (shooting) rangedPose(p, type, t)
    if (type.endsWith('cavalry')) riding(p, motion, t)
    return p
  })
  if (type === 'ranger') clips.forEach(bowTracks)
  if (type.endsWith('cavalry')) {
    const death = clips.find(clip => clip.name === 'Death')
    const times = Array.from({ length: 33 }, (_, i) => i / 32)
    death.tracks.push(
      new VectorKeyframeTrack(
        'Mount.position',
        times,
        times.flatMap(t => {
          const fall = (1 - Math.cos(t * Math.PI)) / 2
          return [-1.17 * fall, 0.41 * fall, 0]
        }),
      ),
    )
  }
  return clips
}

function riding(p, motion, t) {
  const moving = motion === 'Walk' || motion === 'Run'
  const running = motion === 'Run'
  const cycle = t * 2 * Math.PI
  const step = moving ? Math.sin(cycle) : 0
  const lift = moving ? Math.sin(cycle * 2) : 0
  const fall = motion === 'Death' ? (1 - Math.cos(Math.PI * t)) / 2 : 0
  const bend = motion === 'Combat' ? Math.sin(Math.PI * t) ** 2 : 0
  p.hips = [0, 1.463 + 0.035 * lift, -0.097]
  const q = p.rotations
  q.Hips = [0.12 * step, 0, 0.03 * lift]
  q.Mount = [0.025 * lift, 0, -1.51 * fall]
  q.Neck = [0.035 * Math.sin(cycle) + 0.07 * step + 0.18 * bend, 0, 0]
  q.Tail = [-0.12 - 0.17 * step, 0.13 * Math.cos(cycle), 0.1 * Math.sin(cycle)]
  for (const s of sides) {
    q['Thigh' + s] = [-0.71, 0, s * 0.748]
    q['Knee' + s] = [0.938, 0, -s * 0.688]
    q['Foot' + s] = [-0.21, s * 0.16, 0]
    for (const front of sides) {
      const phase = cycle + (front * s > 0 ? Math.PI : 0) + (front > 0 ? 0.24 : 0)
      const swing = moving ? Math.sin(phase) * (running ? 0.63 : 0.39) : 0
      const flex = moving ? Math.max(0, Math.cos(phase)) * (running ? 0.9 : 0.65) : 0
      q['Leg' + s + '_' + front] = [swing - front * flex * 0.41, 0, s * 0.025]
      q['Shin' + s + '_' + front] = [front * flex, 0, 0]
      q['Hoof' + s + '_' + front] = [-swing - front * flex * 0.59, 0, 0]
    }
  }
}
