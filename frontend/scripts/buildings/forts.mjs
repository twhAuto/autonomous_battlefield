import { cloth, gold, sides, steel } from '../units/rig.mjs'
import { deep, honey, light, oak, pine, shade, slate, stone, tile } from './shop.mjs'

function turret(b, x, z, radius, h, cone) {
  const { column, box } = b
  b.masonry(x,z,radius,.155,h,radius>.3 ? 13 : 8)
  column(shade,x,z,.122,.327,radius*1.17,radius,12)
  column(cloth,x,z,h-.248,h-.094,radius*1.035,radius*1.035,24)
  column(gold,x,z,h-.122,h-.098,radius*1.056,radius*1.056,24)
  column(shade,x,z,h-.092,h+.025,radius,radius*1.172,12)
  column(light,x,z,h+.024,h+.092,radius*1.172,radius*1.172,12)
  for (const s of sides) {
    box(deep,x,h-.467,z+s*(radius-.004),.093,.242,.043)
    box(honey,x,h-.469,z+s*radius,.032,.169,.046)
    box(deep,x+s*(radius-.004),h-.467,z,.041,.24,.093)
    box(honey,x+s*radius,h-.469,z,.046,.17,.032)
  }
  if (cone) {
    for (let i=0;i<4;i++) {
      const r = radius*1.325
      column(tile[i],x,z,h+.085+r*.4*i,h+.085+r*.4*(i+1),r*(1.04-i/4),r*(.75-i/4),12)
    }
    b.oval(gold,x,h+.088+radius*2.12,z,.046,.062,.046)
  } else {
    for (let i=0;i<12;i++) {
      const a = i*Math.PI/6
      box(light,x+radius*.98*Math.cos(a),h+.169,z+radius*.98*Math.sin(a),.153,.169,.151)
    }
  }
}

export function castle(b) {
  const { box, window, banner, column } = b
  for (const s of sides) {
    box(stone,s*.511,.538,0,.193,.818,1.13)
    box(stone,0,.533,s*.494,1.16,.837,.217)
    for (const a of sides) turret(b,s*.499,a*.457,.212,a===1?1.215:1.493,true)
    for (let i=-1;i<=1;i++) {
      box(light,s*.515,.981,i*.214,.18,.176,.139)
      box(light,i*.216,.981,s*.494,.132,.176,.192)
    }
  }
  box(stone,0,1.141,-.061,.768,1.226,.664)
  box(shade,0,1.628,-.061,.827,.112,.734)
  box(cloth,0,1.736,-.061,.846,.112,.746)
  for (const x of [-.206,0,.206]) {
    window(x,1.371,.277,.109,.298)
    window(x,1.371,-.397,.109,.298)
  }
  for (const s of sides) {
    box(cloth,s*.618,.642,0,.036,.518,.261)
    b.oval(gold,s*.645,.678,0,.031,.111,.089,6)
    box(oak,s*.389,1.341,-.061,.043,.317,.132)
    box(honey,s*.397,1.341,-.061,.05,.261,.081)
  }
  b.roof(0,1.792,-.061,.946,.825,.386)
  box(shade,0,.574,.586,.621,.841,.127)
  b.door(0,.135,.651,.398,.721)
  for (let i=0;i<3;i++) box(stone,0,.134-i*.042,.687+i*.072,.496,.085,.165)
  for (const s of sides) {
    column(gold,s*.286,.679,.844,1.115,.018)
    box(cloth,s*.24,.997,.684,.133,.277,.031)
    b.oval(gold,s*.24,1.021,.708,.041,.051,.014,4)
  }
  banner(0,2.194,-.061,1.015)
}

export function tower(b) {
  turret(b,0,0,.443,1.691,false)
  b.door(0,.141,.443,.294,.596)
  for (const s of sides) {
    b.box(cloth,s*.267,1.195,.368,.139,.416,.032)
    b.oval(gold,s*.267,1.26,.391,.045,.063,.016,4)
  }
  b.column(slate,0,0,1.783,1.827,.368)
  b.banner(0,1.807,0,1.082)
}

export function outpost(b) {
  const { box, stroke, column } = b
  for (const s of sides) {
    for (const a of sides) {
      box(oak,s*.342,.816,a*.35,.093,1.349,.099)
      stroke(pine,[s*.342,.296,a*.35],[s*.342,1.14,-a*.35],.063,.063,4)
    }
    stroke(pine,[s*.342,.309,-.35],[-s*.342,1.14,-.35],.058,.058,4)
    box(oak,s*.156,.664,.414,.051,1.089,.054)
    box(cloth,0,1.263,s*.468,.962,.244,.049)
    box(pine,s*.453,1.296,0,.091,.293,.961)
    box(gold,0,1.37,s*.482,.973,.03,.057)
    for (let i=-2;i<=2;i++) {
      const top=.57+.061*Math.cos(i*3)
      column(oak,s*.561,.176*i,.124,top,.091,.077,7)
      column(pine,s*.561,.176*i,top,top+.126,.077,0,7)
    }
  }
  for (let i=0;i<6;i++) box(pine,0,.283+.146*i,.425,.303,.046,.052)
  box(oak,0,1.103,0,1,.108,1)
  box(steel,0,1.241,.498,.142,.138,.063)
  b.roof(0,1.58,0,1.116,1.068,.326)
  b.banner(-.368,1.94,0,.737)
}
