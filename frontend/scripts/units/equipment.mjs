// Costume pieces use coordinates relative to the palm. Each item has one
// joint, so it can follow the pose without bending with the sleeve.
import { cloth, dark, gold, iron, leather, rim, sides, steel } from './rig.mjs'

const oak = '#985b35'
const jade = '#58cf91'

function inHand(r, hand, s) {
  const x = s*.298, y = .818, z = .079
  const bone = r.joint(s < 0 ? 'RightItem' : 'LeftItem',hand,x,y,z)
  const at = ([a,b,c]) => [x+a, y+b, z+c]
  return {
    bone, at,
    stroke: (tint, a,b,...sizes) => r.stroke(bone,tint,at(a),at(b),...sizes),
    oval: (tint, p,...sizes) => r.round(bone,tint,...at(p),...sizes),
    panel: (tint,p,...sizes) => r.block(bone,tint,...at(p),...sizes),
    ribbon: (tint,sample) => r.surface(bone,tint,9,4,(u,v)=>at(sample(u,v))),
  }
}

function sabre({ stroke, oval }, s) {
  stroke(leather,[0,-.14,0],[0,.15,0],.025)
  oval(gold,[0,-.135,0],.041,.042,.034)
  stroke(gold,[-.149,.093,0],[.149,.136,0],.034,.028,5)
  stroke(steel,[0,.12,0],[s*.025,.56,0],.064,.052,4)
  stroke(rim,[s*.025,.56,0],[s*.09,.799,0],.053,0,4)
  oval(gold,[0,.126,0],.055,.055,.054)
  oval(cloth,[0,.126,.045],.03,.031,.024)
}

function standard({ stroke, oval, ribbon }, mounted) {
  const h = mounted ? 1.09 : 1.29
  stroke(oak,[0,-.76,0],[0,h,0],.029,.025)
  for (const y of [-.76,.12,h-.24,h]) oval(gold,[0,y,0],.044,.042,.043)
  stroke(rim,[0,h,0],[0,h+.264,0],.084,0,5)
  for (const edge of [false,true]) ribbon(edge ? gold : cloth, (u,v)=>[
    -.024-.46*u, h-.046-.199*(1-u)*(edge ? v*.122 : v)-.074*u, .04*Math.sin(u*7)+(edge?.006:0),
  ])
}

function buckler({ oval }) {
  oval(iron,[0,0,.088],.304,.304,.064,16)
  oval(gold,[0,0,.111],.3,.3,.069,16)
  oval(cloth,[0,0,.137],.266,.266,.071,16)
  oval(gold,[0,0,.18],.125,.125,.083,12)
  oval(steel,[0,0,.211],.091,.091,.074,12)
}

function bow(r, { stroke, oval, at, bone }, horizontal) {
  const draw = horizontal ? null : r.joint('Draw',bone,...at([0,0,0]))
  if (draw) {
    const arrow = r.joint('Arrow',draw,...at([.046,0,-.23]))
    r.stroke(arrow,oak,at([.046,0,-.23]),at([.046,0,.437]),.013)
    r.stroke(arrow,rim,at([.046,0,.405]),at([.046,0,.514]),.039,0,4)
    r.stroke(arrow,cloth,at([.046,0,-.208]),at([.046,0,-.111]),.034,.016,4)
  }
  const p = (a,b) => horizontal ? [a,.19+b,-.03] : [0,a,b]
  if (horizontal) stroke(iron,[0,-.21,0],[0,.47,0],.051,.039,5)
  for (const s of sides) {
    let prev = p(0,0)
    const width = horizontal ? .43 : .64
    for (let i=1; i<=9; i++) {
      const t=i/9
      const next=p(s*t*width,-.22*t**1.6+.06*t**8)
      stroke(i===9 || i===3 ? gold : oak,prev,next,.038-.02*t)
      prev=next
    }
    if (horizontal) stroke(rim,prev,p(0,-.23),.006)
    else r.surface(draw,rim,5,1,(u,v)=>{
      const a = u*2*Math.PI
      return [...at([.007*Math.cos(a),s*.64*v,-.23+.07*v+.007*Math.sin(a)]),1,v]
    })
  }
  oval(gold,p(0,0),.061,.052,.045)
}

function pack(r, chest, type) {
  if (type === 'engineer') {
    r.block(chest,leather,0,1.27,-.258,.34,.4,.21)
    for (const s of sides) r.block(chest,gold,s*.109,1.27,-.364,.035,.396,.012)
    r.stroke(chest,'#ddd6bb',[-.241,1.5,-.25],[.241,1.5,-.25],.085)
  } else if (type === 'ranger' || type === 'crossbowman') {
    r.stroke(chest,leather,[.074,1.02,-.305],[-.183,1.48,-.222],.085,.113,12)
    r.stroke(chest,gold,[-.158,1.446,-.23],[-.183,1.48,-.222],.118)
    for (let i=0; i<5; i++) {
      const x = -.28+.038*i, h = 1.739-.031*(i%3)
      r.stroke(chest,oak,[x+.129,1.42,-.256],[x,h,-.26],.012)
      r.stroke(chest,i%2 ? cloth : rim,[x+.039,h-.093,-.26],[x,h,-.26],.034,.018,4)
    }
  }
}

function staff({ stroke, oval }) {
  stroke(oak,[0,-.868,0],[0,.824,0],.027)
  for (const s of sides) {
    stroke(jade,[0,.752,0],[s*.174,.948,0],.071,.002,6)
    stroke(gold,[0,.759,.06],[s*.167,.94,.014],.009)
  }
  oval(gold,[0,.824,0],.066,.062,.067)
  oval(jade,[0,.914,0],.073,.117,.073)
}

export function equipment(r, {chest, hands}, type) {
  pack(r,chest,type)
  const right = inHand(r,hands.get(-1),-1)
  if (type === 'striker') {
    sabre(right,-1)
    sabre(inHand(r,hands.get(1),1),1)
  } else if (type === 'pikeman' || type === 'heavy_cavalry') {
    standard(right, type === 'heavy_cavalry')
    buckler(inHand(r,hands.get(1),1))
  } else if (type === 'raider_cavalry') {
    sabre(right,-1)
    buckler(inHand(r,hands.get(1),1))
  } else if (type === 'scout') {
    right.stroke(leather,[0,-.126,0],[0,.353,0],.049,.069)
    for (const y of [-.129,.174,.359]) right.oval(gold,[0,y,0],.073,.03,.073)
    right.oval('#5cdbef',[0,.378,0],.051,.022,.051)
    r.stroke(chest,'#efdbad',[-.19,1.067,-.295],[.19,1.486,-.222],.072)
  } else if (type === 'engineer') {
    right.stroke(oak,[0,-.13,0],[0,.403,0],.029)
    right.panel(iron,[0,.385,0],.32,.133,.115)
    for (const s of sides) right.panel(steel,[s*.148,.385,0],.042,.149,.129)
    right.oval(gold,[0,.385,.06],.044,.044,.013)
  } else if (type === 'herbalist') {
    staff(right)
    const flask = inHand(r,hands.get(1),1)
    flask.oval(jade,[0,-.137,0],.097,.107,.097,12)
    flask.stroke(gold,[0,-.058,0],[0,.082,0],.036)
  } else if (type === 'gunner') {
    right.stroke(leather,[0,-.18,0],[0,.325,0],.079,.052,5)
    right.stroke(iron,[0,.303,0],[0,.85,0],.052,.068)
    for (const y of [.272,.435,.832]) right.oval(gold,[0,y,0],.074,.033,.074)
  } else {
    bow(r,right,type === 'crossbowman')
  }
}
