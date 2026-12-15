import { cloth, gold, iron, sides, steel } from '../units/rig.mjs'
import { deep, honey, light, oak, pine, shade, slate, stone } from './shop.mjs'

const terra = ['#8e402f','#b65234','#c96c48','#b45838']
const moss = ['#275651','#488779','#326659']
const flax = ['#b07636','#d39b48','#d8b363']

export function barracks(b) {
  b.house(0,-.079,1.308,.918,1.127,terra,.527)
  b.door(0,.156,.382,.337,.643)
  for (const s of sides) {
    b.window(s*.463,.588,.391,.159,.206)
    b.box(oak,s*.302,.622,.395,.059,.869,.059)
    b.box(cloth,s*.304,.721,.434,.164,.332,.036)
    b.oval(gold,s*.304,.709,.478,.097,.119,.034,6)
    b.oval(iron,s*.304,.721,.501,.071,.084,.024,6)
    b.fence(s*.479,.539,.341)
  }
  b.chimney(-.447,-.251,1.762)
  b.banner(.23,1.684,-.079,.779)
}

export function range(b) {
  b.house(0,-.347,1.094,.522,.872,moss,.331)
  for (const s of sides) {
    const x = .323*s
    for (const a of sides) b.stroke(oak,[x+a*.158,.163,.381],[x,.874,.154],.041)
    b.stroke(pine,[x,.163,-.063],[x,.804,.171],.044)
    const rings=[oak,light,'#b53134',light,'#b53134',honey]
    rings.forEach((t,i)=>b.disk(t,x,.694,.177+.023*i,.279-.046*i,i ? .027 : .082))
    b.fence(s*.328,-.034,.514)
  }
  b.banner(-.417,1.214,-.348,.746)
}

export function stables(b) {
  const { box, oval, stroke } = b
  box(oak,0,.593,-.442,1.213,.876,.084)
  for (const s of [-1,0,1]) {
    box(pine,s*.609,.601,-.107,.078,.901,.792)
    box(oak,s*.609,.653,.293,.088,1,.091)
  }
  box(cloth,0,1.024,.303,1.295,.226,.061)
  for (const s of sides) {
    stroke(oak,[s*.655,.27,-.396],[s*.655,1.013,.226],.038,.038,4)
    box(cloth,s*.655,.916,-.087,.034,.162,.729)
    box(oak,s*.61,.688,-.463,.083,.861,.083)
  }
  for (const s of sides) {
    const x=s*.292, hide=s===1?'#a45534':'#66545a'
    for (let i=-1;i<=1;i++) box(pine,x,.268+.121*i,.296,.524,.108,.059)
    stroke(hide,[x,.339,.114],[x,.774,.223],.139,.096)
    stroke(hide,[x,.746,.221],[x,.606,.444],.122,.081,10)
    for (const a of sides) {
      stroke(hide,[x+a*.055,.76,.215],[x+a*.103,.893,.24],.049,0,6)
      oval(deep,x+a*.101,.711,.314,.022,.02,.021)
    }
    oval(deep,x,.602,.441,.074,.053,.063)
    stroke(light,[x,.789,.302],[x,.652,.45],.031,.016,5)
    box(oak,x,.46,.299,.566,.082,.094)
  }
  b.roof(0,1.149,-.091,1.484,1.109,.387,flax)
  for (const x of [-.289,.246]) {
    b.column('#cb8d3e',x,.527,.164,.366,.152)
    b.column(flax[2],x,.527,.218,.286,.16)
  }
  b.fence(0,.669,.872)
  b.banner(-.369,1.571,-.09,.691)
}

export function workshop(b) {
  const { box, stroke, disk } = b
  b.house(-.187,-.061,.808,.956,1.017,undefined,.413)
  b.chimney(-.387,-.253,1.727)
  b.chimney(-.126,-.246,1.613)
  box(shade,.414,.441,-.187,.421,.623,.669)
  box(slate,.414,.736,-.186,.481,.088,.731)
  b.door(-.18,.156,.414,.377,.53)
  box(deep,-.18,.387,.544,.345,.319,.082)
  box('#f27333',-.18,.349,.597,.294,.188,.027)
  box(honey,-.18,.334,.61,.225,.122,.03)
  for (let i=0;i<5;i++) box(iron,-.324+i*.072,.376,.633,.022,.307,.032)
  // A brass wheel, with a dark inset for contrast at distance.
  for (let i=0;i<10;i++) {
    const a=i*Math.PI/5
    stroke(steel,[.387,.573,.324],[.387+.355*Math.cos(a),.573+.355*Math.sin(a),.324],.071,.056,4)
  }
  disk(gold,.387,.573,.336,.318,.127)
  disk(iron,.387,.573,.397,.25,.037)
  for (let i=0;i<6;i++) {
    const a=i*Math.PI/3
    stroke(gold,[.387,.573,.432],[.387+.258*Math.cos(a),.573+.258*Math.sin(a),.432],.032)
  }
  disk(steel,.387,.573,.452,.089,.075)
  box(cloth,.424,.528,-.527,.361,.388,.047)
  b.banner(.067,1.471,-.062,.627)
}

export function infirmary(b) {
  const { box, oval } = b
  b.house(0,-.048,1.129,.856,.974,moss,.506)
  b.door(0,.146,.38,.282,.532)
  box(light,0,1.063,.381,.388,.617,.263)
  b.roof(0,1.375,.379,.494,.431,.276,moss)
  b.disk('#21564d',0,1.079,.522,.185,.066)
  for (const s of sides) {
    b.window(s*.397,.609,.38,.14,.231)
    box(pine,s*.392,.305,.491,.331,.216,.177)
    for(let i=-1;i<=1;i++) {
      const x=s*.397+i*.097
      oval('#547443',x,.428,.517,.079,.097,.071)
      oval(i?honey:light,x,.521,.551,.041,.044,.037)
    }
    b.stroke('#a6e39b',[0,.969,.561],[s*.119,1.138,.561],.067,.009,6)
  }
  b.stroke(light,[0,.939,.593],[0,1.211,.592],.018)
  b.banner(0,1.657,.366,.722)
}

export function mine(b) {
  const { box, oval, stroke } = b
  for (const s of sides) {
    for (let i=0;i<3;i++) {
      oval(i%2?stone:shade,s*(.49-.097*i),.347+i*.217,-.156,.326,.391,.469,7)
    }
    box(oak,s*.332,.543,.324,.118,.806,.133)
    box(iron,s*.333,.322,.325,.139,.077,.152)
    stroke(pine,[s*.272,.58,.431],[s*.099,.882,.43],.049,.049,4)
    box(iron,s*.123,.204,.527,.034,.039,.588)
  }
  box(deep,0,.537,.303,.599,.777,.045)
  box(pine,0,.914,.337,.922,.113,.201)
  box(cloth,0,1.012,.367,.859,.118,.141)
  b.roof(0,1.079,-.03,1.117,1.137,.396,terra)
  for (let i=0;i<4;i++) box(oak,0,.17,.379+i*.139,.41,.051,.059)
  box(oak,.457,.336,.462,.358,.242,.294)
  for (const s of sides) b.disk(iron,.46+.118*s,.229,.618,.085,.051)
  for (let i=0;i<9;i++) {
    const x=.447+.1*(i%3-1),z=.456+.093*(Math.floor(i/3)-1)
    oval(i%2 ? '#ffe774' : gold,x,.478+.025*Math.sin(i*6),z,.066,.078,.068,5)
  }
  b.banner(-.245,1.493,-.03,.692)
}
