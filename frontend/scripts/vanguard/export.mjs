// Run with Node 22.15+ from any directory. Only the generated GLB ships.
import { writeModel } from '../units/write.mjs'
import { vanguard } from './model.mjs'
import { animations } from './animation.mjs'

const file = new URL('../../src/features/battles/world/vanguard.glb', import.meta.url)
await writeModel(file, vanguard(), animations)
