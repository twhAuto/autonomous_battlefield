// Wheeled miniatures have a chassis, four independently turning wheels and
// a moving centerpiece. All poses stay relative to the recorded hex.
import { AnimationClip, Quaternion, QuaternionKeyframeTrack, Vector3, VectorKeyframeTrack } from 'three'
import { payloadTrack, siegeAction } from './ranged.mjs'
import { cloth, dark, gold, iron, leather, sides, steel } from './rig.mjs'

const pine = '#b97b43'
const oak = '#77432b'
const xAxis = new Vector3(1, 0, 0)
const wheelRadius = Math.sqrt(3) / (0.8 * 2 * Math.PI)

function wheel(r, body, x, z) {
  const y = wheelRadius,
    side = Math.sign(x)
  const joint = r.joint('Wheel' + side + '_' + Math.sign(z), body, x, y, z)
  const { stroke, surface } = r
  const center = [x, y, z]
  for (const [tint, radius, thickness] of [
    [iron, y, 0.032],
    [pine, y - 0.04, 0.047],
  ]) {
    surface(joint, tint, 20, 6, (u, v) => {
      const a = u * 2 * Math.PI,
        b = v * 2 * Math.PI
      const d = radius - thickness + thickness * Math.cos(b)
      return [x + 0.062 * Math.sin(b), y + d * Math.cos(a), z + d * Math.sin(a)]
    })
  }
  for (let i = 0; i < 8; i++) {
    const a = (i * Math.PI) / 4
    stroke(joint, oak, center, [x, y + 0.277 * Math.cos(a), z + 0.277 * Math.sin(a)], 0.034, 0.028, 4)
  }
  stroke(joint, iron, [x - 0.094, y, z], [x + 0.094, y, z], 0.086)
  stroke(joint, gold, [x + side * 0.092, y, z], [x + side * 0.117, y, z], 0.052)
}

function ram(r, body, top) {
  for (const s of sides) {
    for (let i = 0; i < 8; i++) {
      const z = -0.708 + i * 0.202
      r.stroke(body, i % 3 ? cloth : iron, [0, 1.56, z], [s * 0.593, 1.111, z], 0.146, 0.146, 4)
    }
    r.block(body, gold, s * 0.591, 1.091, 0, 0.043, 0.073, 1.682)
    for (const z of [-0.55, 0.55]) {
      r.block(body, oak, s * 0.424, 0.882, z, 0.119, 0.728, 0.126)
      r.stroke(body, iron, [s * 0.405, 1.22, z], [s * 0.112, 0.799, z], 0.029)
    }
  }
  r.block(body, gold, 0, 1.595, 0, 0.093, 0.084, 1.696)
  r.stroke(top, oak, [0, 0.81, -0.872], [0, 0.81, 0.844], 0.159, 0.161, 12)
  for (const z of [-0.77, -0.52, 0.52, 0.781]) r.stroke(top, iron, [0, 0.81, z - 0.059], [0, 0.81, z + 0.059], 0.175)
  r.stroke(top, steel, [0, 0.81, 0.816], [0, 0.81, 1.104], 0.189, 0.146)
  r.round(top, gold, 0, 0.81, 1.078, 0.15, 0.148, 0.091)
}

function catapult(r, body, top) {
  for (const s of sides) {
    for (const z of [-0.581, 0.581]) {
      r.stroke(body, pine, [s * 0.335, 0.54, z], [s * 0.335, 1.17, 0], 0.099, 0.094, 4)
    }
    r.round(body, gold, s * 0.413, 1.111, 0, 0.056, 0.081, 0.081)
    r.block(body, cloth, s * 0.435, 0.616, 0, 0.024, 0.36, 0.498)
    r.block(body, gold, s * 0.449, 0.474, 0, 0.021, 0.036, 0.506)
  }
  r.stroke(body, iron, [-0.439, 1.114, 0], [0.439, 1.114, 0], 0.071)
  r.stroke(top, oak, [0, 0.596, 0.349], [0, 1.613, -0.462], 0.118, 0.09, 4)
  r.block(top, iron, 0, 0.664, 0.335, 0.366, 0.291, 0.307)
  r.loft(
    top,
    pine,
    0,
    [
      [1.49, 0.066, 0.064, -0.38],
      [1.598, 0.229, 0.231, -0.46],
      [1.69, 0.254, 0.252, -0.49],
    ],
    12,
  )
  r.band(top, gold, 0, 1.673, -0.491, 0.256, 0.048, 0.256)
  const payload = r.joint('Payload', top, 0, 1.737, -0.483)
  r.round(payload, '#555264', 0, 1.737, -0.483, 0.213, 0.214, 0.213, 10)
}

function cannon(r, body, top) {
  for (const s of sides) {
    r.block(body, cloth, s * 0.284, 0.712, 0, 0.168, 0.429, 1.171)
    r.block(body, gold, s * 0.369, 0.877, 0, 0.043, 0.064, 1.184)
    r.round(body, gold, s * 0.38, 0.712, 0, 0.047, 0.107, 0.116)
  }
  r.round(top, iron, 0, 0.85, -0.398, 0.258, 0.249, 0.256, 14)
  r.stroke(top, dark, [0, 0.848, -0.412], [0, 1.134, 0.964], 0.254, 0.163, 18)
  for (const z of [-0.433, -0.24, 0.427, 0.86]) {
    const y = 0.935 + 0.208 * z,
      rad = 0.25 - 0.062 * z
    r.stroke(top, z < 0 ? gold : iron, [0, y, z], [0, y + 0.022, z + 0.109], rad, rad, 18)
  }
  r.stroke(top, gold, [0, 1.117, 0.883], [0, 1.14, 0.987], 0.212, 0.212, 18)
  r.stroke(top, dark, [0, 1.137, 0.978], [0, 1.142, 0.998], 0.135, 0.135, 18)
}

export function carriage(r, type) {
  const body = r.joint('Cart', null, 0, 0)
  const top = r.joint('Crest', body, 0, 1.11, 0)
  for (const s of sides) {
    r.block(body, oak, s * 0.332, 0.405, 0, 0.153, 0.192, 1.48)
    r.block(body, leather, 0, 0.342, s * 0.469, 1.029, 0.122, 0.125)
    for (const z of [-0.469, 0.469]) wheel(r, body, s * 0.524, z)
  }
  for (let i = -3; i <= 3; i++) r.block(body, pine, 0, 0.516, i * 0.195, 0.842, 0.077, 0.182)
  const shape = { catapult, battering_ram: ram, cannon }[type]
  shape(r, body, top)
  const pole = [-0.395, 0.536, -0.65]
  r.stroke(body, oak, pole, [-0.395, 1.77, -0.65], 0.023)
  r.round(body, gold, -0.395, 1.777, -0.65, 0.046, 0.046, 0.046)
  const flag = r.joint('Pennant', body, -0.395, 1.682, -0.65)
  r.surface(flag, cloth, 9, 5, (u, v) => [
    -0.395 + 0.053 * Math.sin(6 * u),
    1.722 - v * 0.308 * (1 - u * 0.47),
    -0.65 - 0.497 * u,
  ])
}

export function carriageClips(r, type) {
  return ['Idle', 'Walk', 'Run', 'Combat', 'Death'].map(name => {
    const t = Array.from({ length: 25 }, (_, i) => i / 24)
    const moving = name === 'Walk' || name === 'Run'
    const turn = (bone, angle, axis = xAxis) =>
      new QuaternionKeyframeTrack(
        bone + '.quaternion',
        t,
        t.flatMap(p => new Quaternion().setFromAxisAngle(axis, angle(p)).toArray()),
      )
    const action = p => (name === 'Combat' ? siegeAction(type, p) : 0)
    const drop = p => (name === 'Death' ? p * p * (3 - 2 * p) : 0)
    const tracks = [
      turn('Pennant', p => 0.19 * Math.sin(2 * Math.PI * p), new Vector3(0, 1, 0)),
      turn('Cart', p => drop(p) * 1.18, new Vector3(0, 0, 1)),
      new VectorKeyframeTrack(
        'Cart.position',
        t,
        t.flatMap(p => [0, 0.354 * drop(p), 0]),
      ),
      turn('Crest', p => (type === 'catapult' ? action(p) * 1.1 : 0)),
      new VectorKeyframeTrack(
        'Crest.position',
        t,
        t.flatMap(p => [0, 1.11, action(p) * { battering_ram: 0.296, cannon: -0.178, catapult: 0 }[type]]),
      ),
    ]
    if (type === 'catapult') tracks.push(payloadTrack(t, name === 'Combat'))
    if (moving)
      for (const bone of r.joints.filter(b => b.name.startsWith('Wheel'))) {
        tracks.push(turn(bone.name, p => 2 * Math.PI * p))
      }
    return new AnimationClip(name, 1, tracks).optimize()
  })
}
