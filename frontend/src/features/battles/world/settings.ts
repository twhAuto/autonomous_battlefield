import vanguardUrl from './vanguard.glb?url'

export type UnitDetail = 'auto' | 'high' | 'low'
// Vite resolves asset URLs at build time. The scene fetches each type on demand.
const files = import.meta.glob<string>('./units/*.glb', { eager: true, query: '?url', import: 'default' })
export const modelUrls = new Map([['vanguard', vanguardUrl]])
for (const [path, url] of Object.entries(files)) modelUrls.set(path.slice('./units/'.length, -4), url)

const buildings = import.meta.glob<string>('./buildings/*.glb', { eager: true, query: '?url', import: 'default' })
export const buildingUrls = new Map<string, string>()
for (const [path, url] of Object.entries(buildings)) buildingUrls.set(path.slice('./buildings/'.length, -4), url)

export const buildingHeights = new Map([
  ['castle', 2.99], ['defense_tower', 2.65], ['watchtower', 2.65], ['outpost', 2.55],
  ['barracks', 2.32], ['archery_range', 1.84], ['stables', 2.16], ['infirmary', 2.25],
])

export const unitSettings = {
  detailPixels: 42,
  scale: .8,
  scaleByType: new Map([['heavy_cavalry', .72], ['raider_cavalry', .72]]),
  markerHeight: new Map([['heavy_cavalry', 2.08], ['raider_cavalry', 1.94], ['pikeman', 2.24]]),
}

// Art direction and camera tuning are independent of replay coordinates and timing.
// Distances use the same units as the map (one hex has a radius of one).
export const cameraSettings = {
  fieldOfView: 38,
  overview: { elevation: 45, bearing: 0, minElevation: 30, maxElevation: 65 },
  ground: { elevation: 6, distance: 4.9, minElevation: 4 },
  focusHeight: .9, clearance: .85,
  minDistance: 2.8, maxDistanceFactor: 1.45,
  rotateSpeed: .21, damping: .28, panStep: 28,
}

export const countryside = {
  relief: .48, ridgeHeight: 16, treeDensity: .235, grassDensity: 34,
  grass: ['#374f31', '#7b913e', '#c2ad56'], track: '#ac845d',
  stone: ['#666358', '#a2967c', '#878477'],
  pine: ['#173b32', '#28533b', '#477042'],
  oak: ['#47662e', '#74883b', '#998336'],
  shadowSize: 1024, detailedShadowPixels: 38, maxPixelRatio: 1.5,
}

export interface Lighting {
  label: string
  direction: [number, number, number]
  sunlight: string
  intensity: number
  sky: string
  horizon: string
  ambient: string
  bounce: string
  haze: number
}

export const lighting = {
  afternoon: {
    label: 'Afternoon', direction: [-.9, .86, -.48], sunlight: '#ffdfa6', intensity: 2.85,
    sky: '#327dbc', horizon: '#ffeace', ambient: '#e3f2ff', bounce: '#c3a586', haze: 104,
  },
  dawn: {
    label: 'Misty dawn', direction: [.64, .41, -.83], sunlight: '#ffbf86', intensity: 2.55,
    sky: '#4f6999', horizon: '#fbd7c6', ambient: '#b6d3ff', bounce: '#9f8790', haze: 55,
  },
} satisfies Record<string, Lighting>
export type LightingId = keyof typeof lighting
export const defaultLighting: LightingId = 'afternoon'
