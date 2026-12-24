// Rebuild a named unit, or the entire set of non-Vanguard miniatures.
import { rig } from './rig.mjs'
import { writeModel } from './write.mjs'
import { person } from './people.mjs'
import { personClips } from './motion.mjs'
import { horse } from './horse.mjs'
import { carriage, carriageClips } from './siege.mjs'

const soldiers = ['striker', 'ranger', 'pikeman', 'herbalist', 'scout', 'engineer', 'crossbowman', 'gunner']
const mounted = ['raider_cavalry', 'heavy_cavalry']
const vehicles = ['catapult', 'battering_ram', 'cannon']
const types = [...soldiers, ...mounted, ...vehicles]
const requested = process.argv.slice(2)
for (const type of requested.length ? requested : types) {
  if (!types.includes(type)) throw new Error('Unknown model ' + type)
  const r = rig()
  let animations
  if (vehicles.includes(type)) {
    carriage(r, type)
    animations = carriageClips(r, type)
  } else {
    const mount = mounted.includes(type) ? horse(r, type === 'heavy_cavalry') : null
    person(r, type, mount)
    animations = personClips(type)
  }
  const file = new URL('../../src/features/battles/world/units/' + type + '.glb', import.meta.url)
  await writeModel(file, r.finish(type), animations, 256)
}
