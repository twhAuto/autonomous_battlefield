import { VectorKeyframeTrack } from 'three'
import { pose, motionClips } from '../vanguard/animation.mjs'
import { bowTracks, rangedPose } from './ranged.mjs'
import { sides } from './rig.mjs'

function gearPose(type, motion, t, action) {
  const { anticipation, drive, sweep, settle } = action
  const strike = drive + .13*settle
  const sway = motion === 'Run' || motion === 'Walk' ? .12*Math.sin(2*Math.PI*t) : 0
  const fall = motion === 'Death' ? (1-Math.cos(Math.PI*t))/2 : 0
  const angle = {
    striker: .59-1.21*anticipation+1.06*strike, pikeman: .16-.26*anticipation+1.31*drive, ranger: .08-.16*strike,
    herbalist: .16, scout: 1.19, engineer: .56-1.21*anticipation+1.03*strike, crossbowman: 1.44,
    gunner: 1.08+.42*strike, raider_cavalry: .48-.84*anticipation+1.07*strike, heavy_cavalry: .54-.32*anticipation+.96*drive,
  }[type]
  const props = { RightItem: [angle*(1-fall)+1.57*fall+sway, -.48*fall, .16+.24*fall] }
  if (['striker','raider_cavalry','engineer'].includes(type)) {
    props.RightItem[1] += .48*sweep - .42*anticipation
    props.RightItem[2] += .44*anticipation - .83*sweep
  }
  if (type === 'striker') props.LeftItem = [.45+sway+.48*strike+1.09*fall,.17,-.51]
  if (type === 'herbalist') props.LeftItem = [.09+1.48*fall,0,0]
  if (type === 'pikeman' || type.endsWith('cavalry')) props.LeftItem = [-.15-1.42*fall,.42,-.08]
  return props
}

export function personClips(type) {
  const clips = motionClips((motion,t) => {
    const shooting = motion === 'Combat' && ['ranger','crossbowman','gunner'].includes(type)
    const p = pose(shooting ? 'Idle' : motion,t)
    p.props = gearPose(type,motion,t,p.action)
    if (shooting) rangedPose(p,type,t)
    if (type.endsWith('cavalry')) riding(p,motion,t)
    return p
  })
  if (type === 'ranger') clips.forEach(bowTracks)
  if (type.endsWith('cavalry')) {
    const death = clips.find(clip => clip.name === 'Death')
    const times = Array.from({ length: 33 }, (_, i) => i / 32)
    death.tracks.push(new VectorKeyframeTrack('Mount.position', times,
      times.flatMap(t => {
        const fall = (1 - Math.cos(t * Math.PI)) / 2
        return [-1.17 * fall, .41 * fall, 0]
      })))
  }
  return clips
}

function riding(p,motion,t) {
  const moving = motion === 'Walk' || motion === 'Run'
  const running = motion === 'Run'
  const cycle = t*2*Math.PI
  const step = moving ? Math.sin(cycle) : 0
  const lift = moving ? Math.sin(cycle*2) : 0
  const fall = motion === 'Death' ? (1-Math.cos(Math.PI*t))/2 : 0
  const bend = motion === 'Combat' ? Math.sin(Math.PI*t)**2 : 0
  p.hips = [0,1.463+.035*lift,-.097]
  const q = p.rotations
  q.Hips = [.12*step,0,.03*lift]
  q.Mount = [.025*lift,0,-1.51*fall]
  q.Neck = [.035*Math.sin(cycle)+.07*step+.18*bend,0,0]
  q.Tail = [-.12-.17*step,.13*Math.cos(cycle),.1*Math.sin(cycle)]
  for (const s of sides) {
    q['Thigh'+s] = [-.71,0,s*.748]
    q['Knee'+s] = [.938,0,-s*.688]
    q['Foot'+s] = [-.21,s*.16,0]
    for (const front of sides) {
      const phase = cycle + (front*s>0 ? Math.PI : 0) + (front>0 ? .24 : 0)
      const swing = moving ? Math.sin(phase)*(running ? .63 : .39) : 0
      const flex = moving ? Math.max(0,Math.cos(phase))*(running ? .9 : .65) : 0
      q['Leg'+s+'_'+front] = [swing-front*flex*.41,0,s*.025]
      q['Shin'+s+'_'+front] = [front*flex,0,0]
      q['Hoof'+s+'_'+front] = [-swing-front*flex*.59,0,0]
    }
  }
}
