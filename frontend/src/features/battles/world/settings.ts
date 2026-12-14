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
  relief: .52, ridgeHeight: 12, treeDensity: .32, grassDensity: 6,
  grass: ['#657236', '#a0a84b', '#d0b569'], track: '#b79461',
  stone: ['#766f62', '#b2a389', '#827e76'],
  pine: ['#254333', '#365831', '#4d6932'],
  oak: ['#5d7227', '#839330', '#ab8027'],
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
