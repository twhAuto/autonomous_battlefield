// The infantry and mounted riders share a rest pose and joint names. Their
// proportions, dress, headgear and equipment are authored in the bind pose.
import { cloth, dark, gold, iron, leather, mail, rim, sides, steel } from './rig.mjs'
import { equipment } from './equipment.mjs'

const linen = '#f6ebce'
const bronze = '#be7950'
const pine = '#26644d'
const indigo = '#334065'
const charcoal = '#3d3541'

// Primary fabric, outer layer, headgear, mantle length.
const costume = {
  striker: [charcoal, bronze, 'wrap', .47],
  pikeman: [mail, steel, 'spire', .64],
  ranger: [pine, leather, 'hood', .83],
  herbalist: [linen, pine, 'hood', .54],
  scout: ['#347b81', charcoal, 'wrap', .61],
  engineer: ['#ba7d46', leather, 'goggles', .24],
  crossbowman: [indigo, iron, 'kettle', .51],
  gunner: ['#762f41', charcoal, 'hat', .68],
  raider_cavalry: ['#803f35', bronze, 'wrap', .55],
  heavy_cavalry: [mail, steel, 'crown', .62],
}

function face(r, head, type, fabric, coat, cap) {
  const { round, loft, stroke, band } = r
  const mask = cap === 'crown' || cap === 'spire'
  const skin = type === 'scout' || type === 'engineer' ? '#ad6745' : '#dfa574'
  round(head, dark, 0, 1.663, -.023, cap === 'hood' ? .11 : .142, .154, .113, 14)
  round(head, mask ? dark : skin, 0, 1.651, .026, .109, .15, .12, 16)
  for (const s of sides) {
    if (!mask) {
      round(head, dark, s*.043, 1.668, .139, .013,.017,.008)
      stroke(head, leather, [s*.018,1.694,.143], [s*.075,1.709,.125],.009)
    }
    if (cap === 'goggles') {
      round(head, gold, s*.06,1.69,.135,.062,.06,.03,12)
      round(head, '#28546b',s*.06,1.69,.151,.048,.047,.029,12)
      round(head, rim, s*.06-.012,1.704,.177,.013,.01,.006)
    }
  }
  if (!mask) round(head, skin, 0,1.632,.143,.02,.028,.018)
  const scarf = mask ? steel : cap === 'wrap' ? charcoal : cloth
  loft(head, scarf, 0, [[1.47,.147,.13], [1.525,.146,.156], [1.58,.13,.162],
    [mask ? 1.65 : 1.618,.128,.158]], 20, (p,a,v) => {
    p[2] += .028 * v * Math.max(0,1-Math.abs(a))
    p[1] += .035 * (1-Math.cos(a)) * v
  })
  if (mask) {
    for (const s of sides) {
      round(head, gold, s*.142,1.664,0,.022,.038,.037)
      for (const i of [1,2,3]) round(head, dark,s*i*.023,1.602,.18-i*.011,.006,.022,.008,5)
    }
    stroke(head, gold, [0,1.57,.18], [0,1.74,.16], .011)
  }
  if (cap === 'hood') {
    // A deep folded cowl with a cutaway at the face.
    const hood = type === 'herbalist' ? pine : fabric
    for (const trim of [false,true]) {
      r.surface(head, trim ? gold : hood, 24, 8, (u,v) => {
        const a = (u-.5)*2*Math.PI
        const lift = Math.max(0, Math.cos(a)) ** 2
        const t = trim ? .02*v : v
        const w = .207 * (1-t**2.6) * (1-.09*Math.sin(t * 4.5))
        return [w*Math.sin(a),1.475+.412*t+.264*lift*(1-t), -.03 + w*Math.cos(a)-.118*t**3 + .053*lift*(1-t)+(trim?.004:0)]
      })
    }
    if (type === 'herbalist') for (const s of sides) {
      stroke(head,pine,[s*.12,1.59,.096],[s*.205,1.82,.053],.055,.004,5)
      round(head,linen,s*.141,1.667,.113,.037,.035,.028)
    }
  } else {
    const hat = mask || cap === 'kettle' ? steel : coat
    const brim = cap === 'hat' ? .306 : cap === 'kettle' ? .237 : .16
    const top = cap === 'spire' ? 1.976 : cap === 'hat' ? 1.89 : 1.836
    loft(head,hat,0,[[1.69,brim,brim+.014],[1.72,brim*.95,brim],[1.749,.148,.154],
      [1.808,.122,.135],[top,.024,.028],[top+.005,0,0]], 20,(p,a,v)=>{
      if (cap === 'hat') p[1] += .094*Math.sin(a)**2*(1-v)
    })
    band(head, cap === 'wrap' ? cloth : gold,0,1.748,0,.155,.043,.159)
    if (cap === 'crown') {
      for (const s of [-1,0,1]) stroke(head,gold,[s*.105,1.739,.1],[s*.142,1.964-.06*Math.abs(s),.073],.05,0,5)
    }
    if (['wrap','hat','crown'].includes(cap)) {
      const side = type === 'striker' ? -1 : 1
      const count = cap === 'crown' ? 5 : type === 'scout' ? 1 : 3
      for (let i=0; i<count; i++) {
        const x = side * (.088+.019*i)
        loft(head, i===1 ? linen : cloth, x, [[1.74,.017,.02,-.03],
          [1.86,.031,.051,-.082,side*.032],[1.995,.024,.055,-.204,side*(.046+i*.01)],
          [2.046-.029*i,0,0,-.325,side*(.062+i*.014)]], 7)
      }
    }
  }
}

function dress(r, parts, type, fabric, coat, length) {
  const { hips, chest, mantle, thighs } = parts
  const { loft, band, round, surface, stroke } = r
  loft(chest, fabric, 0, [[.95,.184,.141,0,0,1],[1.13,.17,.129],[1.32,.22,.162],
    [1.415,.232,.142],[1.49,.173,.109],[1.54,.097,.088]],18)
  const apron = type === 'engineer'
  const long = type === 'herbalist'
  const mounted = type.endsWith('cavalry')
  for (const s of sides) {
    loft(thighs.get(s), long ? linen : fabric, s*.103, [
      [long ? .47 : .765,.116,.145],[.894,.121,.148],[1.03,.097,.13,0,0,1],
    ], 12)
    stroke(chest, coat, [s*.167,1.459,.084],[s*.08,1.068,.133],.036)
    round(chest, gold, s*.144,1.388,.13,.029,.031,.023)
  }
  for (const s of [-1,0,1]) {
    surface(chest,s ? gold : apron ? leather : cloth, 8, 6, (u,v) => {
      const w = (apron ? .15 : .106) + .022*v
      const x = s ? s*(w+.01*(u-.5)) : w*(2*u-1)
      return [x,1.075+.372*v,.159+.034*Math.sin(Math.PI*v)-1.26*x*x+(s ? .004 : 0),1,.42*(1-v)**4]
    })
  }
  // A diamond badge echoes the field colors even at oblique angles.
  round(chest,gold,0,1.308,.196,.068,.086,.018,4)
  round(chest,coat,0,1.308,.208,.045,.059,.014,4)
  round(chest,linen,0,1.308,.218,.013,.022,.009,6)
  band(hips, leather, 0,1.036,0,.197,.1,.168)
  band(hips, gold, 0,1.076,0,.199,.012,.17)
  r.block(hips, gold,0,1.035,.17,.09,.058,.023)
  for (const s of sides) round(hips,leather,s*.175,.96,.062,.059,.073,.078)
  for (const edge of [false, true]) {
    surface(mantle,edge ? gold : cloth,18,7,(u,v)=>{
      const t = edge ? .037+.037*v : v
      const x = 2*u-1, hem = 1-t
      return [x*(.207+.083*hem),1.474-length*hem+.058*x*x*hem,
        -.153-(mounted ? .39 : .176)*hem+.02*Math.cos(13*x)+.03*x*x-(edge?.004:0),.82+.15*Math.sin(13*x), t*t]
    })
  }
  band(chest, cloth,0,1.481,0,.212,.083,.193)
  band(chest, gold,0,1.455,0,.215,.012,.196)
}

function limbs(r, parts, s, coat, fabric) {
  const { joint, loft, round, band } = r
  const x = s*.115
  const thigh = joint('Thigh'+s, parts.hips, x,.94)
  parts.thighs.set(s, thigh)
  const calf = joint('Knee'+s,thigh,x,.533)
  const boot = joint('Foot'+s,calf,x,.118)
  loft(thigh,dark,x,[[.46,.072,.068],[.71,.094,.092],[.949,.108,.105]],12)
  loft(calf,leather,x,[[.117,.069,.067],[.29,.065,.069],[.461,.09,.097],[.543,.081,.08]],12)
  round(calf,coat,x,.515,.047,.091,.1,.084)
  band(calf,gold,x,.429,0,.092,.024,.099)
  round(boot,leather,x,.096,.067,.086,.096,.175,12)
  band(boot,dark,x,.025,.068,.082,.042,.156)
  round(boot,coat,x,.077,.169,.082,.06,.086)
  const a = .298*s
  const upper = joint('Arm'+s,parts.chest,.252*s,1.433)
  const lower = joint('Elbow'+s,upper,a,1.122,-.018)
  const hand = joint('Hand'+s,lower,a,.875,.058)
  round(upper,fabric,a,1.266,0,.086,.215,.091,12)
  loft(upper,coat,a,[[1.286,.098,.118],[1.319,.11,.119],[1.443,.112,.118,0,-s*.033],
    [1.5,.065,.081,0,-s*.04],[1.51,0,0,0,-s*.05]],12)
  band(upper,gold,a,1.309,0,.111,.02,.122)
  round(lower,leather,a,1.12,-.015,.08,.083,.082)
  loft(lower, coat,a,[[.865,.055,.058,.06],[.94,.069,.067,.04],[1.077,.082,.083,-.004]],12)
  band(lower,gold,a,1.035,.009,.083,.023,.086)
  band(lower,leather,a,.903,.05,.066,.046,.067)
  round(hand,leather,a,.823,.079,.062,.089,.066)
  round(hand,leather,a-s*.039,.843,.122,.03,.045,.032)
  parts.hands.set(s,hand)
}

export function person(r, type, parent = null) {
  const hips = r.joint('Hips',parent,0,.94)
  const chest = r.joint('Chest',hips,0,1.045)
  const head = r.joint('Head',chest,0,1.54)
  const mantle = r.joint('Mantle',chest,0,1.42,-.155)
  const parts = { hips, chest, head, mantle, thighs: new Map(), hands: new Map() }
  const [fabric,coat,cap,length] = costume[type]
  for (const s of sides) limbs(r,parts,s,coat,fabric)
  face(r,head,type,fabric,coat,cap)
  dress(r,parts,type,fabric,coat,length)
  equipment(r, parts, type)
}
