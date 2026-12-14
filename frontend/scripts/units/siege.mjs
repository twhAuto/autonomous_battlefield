// Wheeled miniatures have a chassis, four independently turning wheels and
// a moving centerpiece. All poses stay relative to the recorded hex.
import { AnimationClip, Quaternion, QuaternionKeyframeTrack, Vector3, VectorKeyframeTrack } from 'three'
import { payloadTrack, siegeAction } from './ranged.mjs'
import { cloth, dark, gold, iron, leather, sides, steel } from './rig.mjs'

const pine = '#b97b43'
const oak = '#77432b'
const xAxis = new Vector3(1,0,0)
const wheelRadius = Math.sqrt(3)/(.8*2*Math.PI)

function wheel(r, body, x, z) {
  const y = wheelRadius, side = Math.sign(x)
  const joint = r.joint('Wheel'+side+'_'+Math.sign(z),body,x,y,z)
  const { stroke, surface } = r
  const center = [x,y,z]
  for (const [tint, radius, thickness] of [[iron,y,.032],[pine,y-.04,.047]]) {
    surface(joint,tint,20,6,(u,v)=>{
      const a=u*2*Math.PI,b=v*2*Math.PI
      const d=radius-thickness+thickness*Math.cos(b)
      return [x+.062*Math.sin(b),y+d*Math.cos(a),z+d*Math.sin(a)]
    })
  }
  for (let i=0;i<8;i++) {
    const a=i*Math.PI/4
    stroke(joint,oak,center,[x,y+.277*Math.cos(a),z+.277*Math.sin(a)],.034,.028,4)
  }
  stroke(joint,iron,[x-.094,y,z],[x+.094,y,z],.086)
  stroke(joint,gold,[x+side*.092,y,z],[x+side*.117,y,z],.052)
}

function ram(r, body, top) {
  for (const s of sides) {
    for (let i=0;i<8;i++) {
      const z = -.708+i*.202
      r.stroke(body,i%3 ? cloth : iron,[0,1.56,z],[s*.593,1.111,z],.146,.146,4)
    }
    r.block(body,gold,s*.591,1.091,0,.043,.073,1.682)
    for (const z of [-.55,.55]) {
      r.block(body,oak,s*.424,.882,z,.119,.728,.126)
      r.stroke(body,iron,[s*.405,1.22,z],[s*.112,.799,z],.029)
    }
  }
  r.block(body,gold,0,1.595,0,.093,.084,1.696)
  r.stroke(top,oak,[0,.81,-.872],[0,.81,.844],.159,.161,12)
  for (const z of [-.77,-.52,.52,.781]) r.stroke(top,iron,[0,.81,z-.059],[0,.81,z+.059],.175)
  r.stroke(top,steel,[0,.81,.816],[0,.81,1.104],.189,.146)
  r.round(top,gold,0,.81,1.078,.15,.148,.091)
}

function catapult(r, body, top) {
  for (const s of sides) {
    for (const z of [-.581,.581]) {
      r.stroke(body,pine,[s*.335,.54,z],[s*.335,1.17,0],.099,.094,4)
    }
    r.round(body,gold,s*.413,1.111,0,.056,.081,.081)
    r.block(body,cloth,s*.435,.616,0,.024,.36,.498)
    r.block(body,gold,s*.449,.474,0,.021,.036,.506)
  }
  r.stroke(body,iron,[-.439,1.114,0],[.439,1.114,0],.071)
  r.stroke(top,oak,[0,.596,.349],[0,1.613,-.462],.118,.09,4)
  r.block(top,iron,0,.664,.335,.366,.291,.307)
  r.loft(top,pine,0,[[1.49,.066,.064,-.38],[1.598,.229,.231,-.46],[1.69,.254,.252,-.49]],12)
  r.band(top,gold,0,1.673,-.491,.256,.048,.256)
  const payload = r.joint('Payload',top,0,1.737,-.483)
  r.round(payload,'#555264',0,1.737,-.483,.213,.214,.213,10)
}

function cannon(r, body, top) {
  for (const s of sides) {
    r.block(body,cloth,s*.284,.712,0,.168,.429,1.171)
    r.block(body,gold,s*.369,.877,0,.043,.064,1.184)
    r.round(body,gold,s*.38,.712,0,.047,.107,.116)
  }
  r.round(top,iron,0,.85,-.398,.258,.249,.256,14)
  r.stroke(top,dark,[0,.848,-.412],[0,1.134,.964],.254,.163,18)
  for (const z of [-.433,-.24,.427,.86]) {
    const y = .935+.208*z, rad=.25-.062*z
    r.stroke(top,z<0 ? gold : iron,[0,y,z],[0,y+.022,z+.109],rad,rad,18)
  }
  r.stroke(top,gold,[0,1.117,.883],[0,1.14,.987],.212,.212,18)
  r.stroke(top,dark,[0,1.137,.978],[0,1.142,.998],.135,.135,18)
}

export function carriage(r, type) {
  const body = r.joint('Cart',null,0,0)
  const top = r.joint('Crest',body,0,1.11,0)
  for (const s of sides) {
    r.block(body,oak,s*.332,.405,0,.153,.192,1.48)
    r.block(body,leather,0,.342,s*.469,1.029,.122,.125)
    for (const z of [-.469,.469]) wheel(r,body,s*.524,z)
  }
  for (let i=-3;i<=3;i++) r.block(body,pine,0,.516,i*.195,.842,.077,.182)
  const shape = { catapult, battering_ram: ram, cannon }[type]
  shape(r,body,top)
  const pole = [-.395,.536,-.65]
  r.stroke(body,oak,pole,[-.395,1.77,-.65],.023)
  r.round(body,gold,-.395,1.777,-.65,.046,.046,.046)
  const flag = r.joint('Pennant',body,-.395,1.682,-.65)
  r.surface(flag,cloth,9,5,(u,v)=>[-.395+.053*Math.sin(6*u),1.722-v*.308*(1-u*.47),-.65-.497*u])
}

export function carriageClips(r, type) {
  return ['Idle','Walk','Run','Combat','Death'].map(name=>{
    const t = Array.from({length:25},(_,i)=>i/24)
    const moving = name==='Walk' || name==='Run'
    const turn = (bone, angle, axis=xAxis) => new QuaternionKeyframeTrack(bone+'.quaternion',t,
      t.flatMap(p=>new Quaternion().setFromAxisAngle(axis,angle(p)).toArray()))
    const action = p=>name==='Combat' ? siegeAction(type,p) : 0
    const drop = p=>name==='Death' ? p*p*(3-2*p) : 0
    const tracks = [
      turn('Pennant',p=>.19*Math.sin(2*Math.PI*p),new Vector3(0,1,0)),
      turn('Cart',p=>drop(p)*1.18,new Vector3(0,0,1)),
      new VectorKeyframeTrack('Cart.position',t,t.flatMap(p=>[0,.354*drop(p),0])),
      turn('Crest',p=>type==='catapult' ? action(p)*1.1 : 0),
      new VectorKeyframeTrack('Crest.position',t,t.flatMap(p=>[0,1.11,
        action(p)*({battering_ram:.296,cannon:-.178,catapult:0}[type])])),
    ]
    if (type === 'catapult') tracks.push(payloadTrack(t,name==='Combat'))
    if (moving) for (const bone of r.joints.filter(b=>b.name.startsWith('Wheel'))) {
      tracks.push(turn(bone.name,p=>2*Math.PI*p))
    }
    return new AnimationClip(name,1,tracks).optimize()
  })
}
