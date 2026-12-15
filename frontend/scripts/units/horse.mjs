import { cloth, dark, gold, iron, leather, rim, sides, steel } from './rig.mjs'

function legs(r, body, hide, heavy) {
  const { joint, round, loft, band } = r
  for (const s of sides) for (const front of sides) {
    const x = s*.178, z = front*.503, key = s+'_'+front
    const thigh = joint('Leg'+key,body,x,1.05,z)
    const shin = joint('Shin'+key,thigh,x,.551,z)
    const hoof = joint('Hoof'+key,shin,x,.129,z)
    loft(thigh,hide,x,[[.515,.07,.068,z],[.713,.098,.103,z-front*.049],
      [.992,.143,.192,z],[1.183,.11,.132,z],[1.258,0,0,z]],12)
    round(shin,heavy ? iron : hide,x,.546,z,.087,.103,.101)
    loft(shin,hide,x,[[.115,.069,.069,z],[.331,.05,.06,z-.025],[.55,.071,.069,z]],10)
    band(shin,cloth,x,.437,z-.012,.073,.092,.08)
    band(shin,gold,x,.47,z-.012,.076,.019,.083)
    loft(hoof,dark,x,[[.001,0,0,z],[.006,.096,.113,z+.029],[.08,.088,.099,z+.025],[.156,.066,.069,z]],12)
  }
}

function head(r, body, hide, heavy) {
  const { joint, round, loft, stroke } = r
  const neck = joint('Neck',body,0,1.18,.48)
  loft(neck,hide,0,[[.91,.245,.211,.507],[1.189,.253,.304,.521],[1.44,.192,.231,.629],
    [1.681,.152,.208,.746],[1.803,.112,.112,.792]],16)
  for (let i=0;i<8;i++) {
    const t=i/7
    round(neck,dark,0,1.316+.505*t,.324+.397*t,.099,.148,.132)
  }
  loft(neck,hide,0,[[1.322,0,0,1.134],[1.367,.117,.121,1.131],[1.486,.123,.193,1.037],
    [1.614,.162,.23,.944],[1.778,.156,.202,.872],[1.861,.078,.123,.824],[1.881,0,0,.81]],16)
  round(neck,'#3f3337',0,1.412,1.158,.129,.109,.124,12)
  stroke(neck,heavy ? steel : rim,[0,1.489,1.218],[0,1.82,1.047],heavy ? .091 : .038,.073,6)
  for (const s of sides) {
    stroke(neck,hide,[s*.086,1.774,.794],[s*.144,2.018,.834],.074,0,7)
    round(neck,dark,s*.142,1.666,1.022,.038,.036,.044)
    round(neck,rim,s*.171,1.683,1.035,.008,.009,.011,5)
    round(neck,dark,s*.077,1.439,1.25,.022,.021,.024,6)
    stroke(neck,leather,[s*.137,1.779,.817],[s*.133,1.451,1.133],.022)
    stroke(neck,gold,[s*.115,1.473,1.148],[0,1.526,1.222],.021)
    round(neck,gold,s*.138,1.478,1.111,.042,.049,.048)
    stroke(neck,leather,[s*.134,1.476,1.099],[s*.243,1.387,.265],.013)
    if (heavy) {
      for (let i=0;i<4;i++) {
        const p = [s*(.214-.015*i),1.27+i*.117,.496+i*.063]
        round(neck,i%2?steel:iron,...p,.064,.132,.233,12)
        round(neck,gold,p[0]+s*.06,p[1],p[2],.013,.019,.019)
      }
    }
  }
}

export function horse(r, heavy) {
  const { joint, round, loft, stroke, surface } = r
  const body = joint('Mount',null,0,0)
  const hide = heavy ? '#636575' : '#a65632'
  round(body,hide,0,1.037,0,.327,.366,.817,20)
  round(body,hide,0,1.088,-.491,.335,.322,.363,16)
  round(body,hide,0,1.088,.456,.313,.336,.346,16)
  legs(r,body,hide,heavy)
  head(r,body,hide,heavy)
  const tail = joint('Tail',body,0,1.23,-.748)
  loft(tail,dark,0,[[.337,.027,.014,-1.128],[.517,.087,.059,-1.04],
    [.927,.091,.126,-.928],[1.197,.071,.114,-.802],[1.271,0,0,-.753]],12)
  // Saddle blanket drapes over the flanks with a scalloped hem.
  const length = heavy ? .624 : .419
  for (const trim of [-1,0,1]) {
    surface(body,trim ? gold : cloth,20,trim ? 1 : 20,(u,v)=>{
      const t = trim ? (trim < 0 ? .008 : .978) + .014*v : v
      const z = 2*u-1, a = (t-.5)*Math.PI
      const h = Math.cos(a)
      const w = Math.sin(a)*(.365+.043*h+(trim?.005:0))
      return [w,1.45-(.327+length)*(1-h)+.052*z*z+.024*Math.cos(z*10)*(1-h),
        z*(heavy?.655:.466)-.097,.92+.08*Math.cos(16*z)]
    })
  }
  for (const s of sides) {
    for (const z of [-.41,.316]) {
      stroke(body, leather,[s*.305,1.279,z],[s*.393,.863,z],.037)
      round(body,gold,s*.391,.911,z,.021,.045,.047)
    }
    if (heavy) round(body,steel,s*.175,1.119,.684,.165,.213,.123)
  }
  round(body,leather,0,1.37,-.11,.297,.101,.371,16)
  return body
}
