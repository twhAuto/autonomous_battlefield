import vanguardUrl from './vanguard.glb?url'

export type UnitDetail = 'high' | 'low'
// Vite resolves asset URLs at build time. The scene fetches each type on demand.
const files = import.meta.glob<string>('./units/*.glb', { eager: true, query: '?url', import: 'default' })
export const modelUrls = new Map([['vanguard', vanguardUrl]])
for (const [path, url] of Object.entries(files)) modelUrls.set(path.slice('./units/'.length, -4), url)

const buildings = import.meta.glob<string>('./buildings/*.glb', { eager: true, query: '?url', import: 'default' })
export const buildingUrls = new Map<string, string>()
for (const [path, url] of Object.entries(buildings)) buildingUrls.set(path.slice('./buildings/'.length, -4), url)

export const buildingHeights = new Map([
  ['castle', 2.99],
  ['defense_tower', 2.65],
  ['watchtower', 2.65],
  ['outpost', 2.55],
  ['barracks', 2.32],
  ['archery_range', 1.84],
  ['stables', 2.16],
  ['infirmary', 2.25],
])

export const unitSettings = {
  scale: 0.8,
  scaleByType: new Map([
    ['heavy_cavalry', 0.72],
    ['raider_cavalry', 0.72],
  ]),
  markerHeight: new Map([
    ['heavy_cavalry', 2.08],
    ['raider_cavalry', 1.94],
    ['pikeman', 2.24],
  ]),
}

// Art direction and camera tuning are independent of replay coordinates and timing.
// Distances use the same units as the map (one hex has a radius of one).
export const cameraSettings = {
  fieldOfView: 38,
  overview: { elevation: 45, bearing: 0, minElevation: 30, maxElevation: 65 },
  ground: { elevation: 6, distance: 4.9, minElevation: 4 },
  focusHeight: 0.9,
  clearance: 0.85,
  minDistance: 2.8,
  maxDistanceFactor: 1.45,
  rotateSpeed: 0.21,
  damping: 0.28,
  panStep: 28,
}

export const countryside = {
  relief: 0.48,
  ridgeHeight: 16,
  treeDensity: 0.235,
  grassDensity: 34,
  grass: ['#374f31', '#7b913e', '#c2ad56'],
  track: '#ac845d',
  stone: ['#666358', '#a2967c', '#878477'],
  pine: ['#173b32', '#28533b', '#477042'],
  oak: ['#47662e', '#74883b', '#998336'],
  shadowSize: 1024,
  detailedShadowPixels: 38,
  maxPixelRatio: 1.5,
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
  cloud: string
  fill: number
}

export const lighting = {
  afternoon: {
    label: 'Afternoon',
    direction: [-0.79, 0.94, -0.39],
    sunlight: '#ffe0b1',
    intensity: 3.02,
    sky: '#287ec3',
    horizon: '#d2e2e6',
    ambient: '#e6f2ff',
    bounce: '#dfb794',
    cloud: '#fff9e4',
    haze: 76,
    fill: 0.78,
  },
  dawn: {
    label: 'Misty dawn',
    direction: [0.49, 0.32, -0.91],
    sunlight: '#ffc19a',
    intensity: 2.24,
    sky: '#516b9b',
    horizon: '#e3ced6',
    ambient: '#b5ceff',
    bounce: '#a18ba6',
    cloud: '#fcdfdb',
    haze: 44,
    fill: 0.62,
  },
  golden: {
    label: 'Golden hour',
    direction: [-0.31, 0.188, -0.96],
    sunlight: '#ffb566',
    intensity: 3.72,
    sky: '#495e91',
    horizon: '#f8bf8c',
    ambient: '#c6d3fb',
    bounce: '#d9a27a',
    cloud: '#ffd3ae',
    haze: 70,
    fill: 0.83,
  },
} satisfies Record<string, Lighting>
export type LightingId = keyof typeof lighting
export const defaultLighting: LightingId = 'afternoon'
