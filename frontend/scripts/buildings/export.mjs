import { writeModel } from '../units/write.mjs'
import { shop } from './shop.mjs'
import { castle, tower, outpost } from './forts.mjs'
import { barracks, range, stables, workshop, infirmary, mine } from './district.mjs'

const designs = new Map(
  Object.entries({
    castle,
    defense_tower: tower,
    outpost,
    economy: mine,
    barracks,
    archery_range: range,
    stables,
    siege_workshop: workshop,
    infirmary,
  }),
)
const requested = process.argv.slice(2)
for (const type of requested.length ? requested : designs.keys()) {
  const design = designs.get(type)
  if (!design) throw new Error('Unknown building ' + type)
  const b = shop()
  design(b)
  const file = new URL('../../src/features/battles/world/buildings/' + type + '.glb', import.meta.url)
  await writeModel(file, b.finish(type), [], 256)
}
