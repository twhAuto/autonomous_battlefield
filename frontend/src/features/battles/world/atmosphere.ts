import {
  BackSide, BoxGeometry, Color, DirectionalLight, Fog, HemisphereLight, Mesh,
  ShaderMaterial, Vector3, type Scene, type Texture,
} from 'three'
import type { Lighting } from './settings'
import type { Terrain } from './terrain'

// View direction keeps clouds and sunlight on the horizon as the camera moves.
function skyDome(noise: Texture) {
  const material = new ShaderMaterial({
    side: BackSide, depthWrite: false, depthTest: false,
    uniforms: {
      sky: { value: new Color() }, horizon: { value: new Color() },
      sun: { value: new Vector3() }, grain: { value: noise },
    },
    vertexShader: `
      varying vec3 direction;
      void main() {
        direction = position;
        vec4 clip = projectionMatrix * vec4(mat3(viewMatrix) * position, 1.0);
        gl_Position = clip;
      }`,
    fragmentShader: `
      varying vec3 direction;
      uniform vec3 sun, sky, horizon;
      uniform sampler2D grain;
      float cloud(vec2 uv) {
        return (texture2D(grain, uv).r - 0.44) / 0.56;
      }
      void main() {
        vec3 ray = normalize(direction);
        float elevation = max(ray.y, 0.0);
        vec3 color = mix(horizon, sky, 1.0 - exp(-elevation * 4.8));
        vec2 p = ray.xz * 0.014 / (elevation + 0.04);
        float mist = cloud(p) * 0.5 + cloud(p * 2.2) * 0.28 +
                     cloud(p * 5.1) * 0.15 + cloud(p * 11.3) * 0.07;
        float cover = smoothstep(0.48, 0.69, mist) * smoothstep(0.04, 0.24, elevation);
        color = mix(color, vec3(1.0, 0.96, 0.88), cover * 0.86);
        float glow = max(dot(ray, sun), 0.0);
        color += vec3(1.0, 0.78, 0.42) * (0.38 * pow(glow, 10.0) + 0.84 * pow(glow, 150.0));
        gl_FragColor = vec4(mix(color, vec3(1.0), smoothstep(0.99935, 0.99955, glow)), 1.0);
        #include <colorspace_fragment>
      }`,
  })
  const sky = new Mesh(new BoxGeometry(), material)
  sky.frustumCulled = false
  sky.renderOrder = -2
  return sky
}

function lights(scene: Scene, terrain: Terrain, fixed: boolean) {
  const { cx, cz, halfWidth, halfDepth, style } = terrain
  const extent = Math.hypot(halfWidth, halfDepth) + (fixed ? 16 : 5)
  const sun = new DirectionalLight()
  const ambient = new HemisphereLight(0xffffff, 0xffffff, 1.46)
  scene.add(sun, sun.target, ambient)
  sun.castShadow = true
  sun.target.position.set(cx, 0, cz)
  const shadow = sun.shadow
  shadow.mapSize.setScalar(style.shadowSize)
  shadow.autoUpdate = !fixed
  shadow.normalBias = .045
  shadow.bias = -.00028
  Object.assign(shadow.camera, { left: -extent, right: extent, top: extent, bottom: -extent, far: extent * 4 })
  shadow.camera.updateProjectionMatrix()
  return {
    sun,
    apply(preset: Lighting) {
      sun.position.fromArray(preset.direction).setLength(extent * 2).add(sun.target.position)
      sun.color.set(preset.sunlight)
      sun.intensity = preset.intensity
      ambient.color.set(preset.ambient)
      ambient.groundColor.set(preset.bounce)
      shadow.needsUpdate = true
    },
    dispose: () => shadow.dispose(),
  }
}

export function atmosphere(ground: Scene, actors: Scene, terrain: Terrain, noise: Texture) {
  const sky = skyDome(noise)
  ground.add(sky)
  const scenery = lights(ground, terrain, true)
  const figures = lights(actors, terrain, false)
  const fog = new Fog(0xffffff)
  ground.fog = actors.fog = fog
  let haze = 0

  return {
    apply(preset: Lighting) {
      scenery.apply(preset)
      figures.apply(preset)
      const { uniforms } = sky.material
      uniforms.sky.value.set(preset.sky)
      uniforms.horizon.value.set(preset.horizon)
      uniforms.sun.value.fromArray(preset.direction).normalize()
      fog.color.set(preset.horizon)
      haze = preset.haze
    },
    focus(distance: number, detailed: boolean) {
      fog.near = Math.max(3, distance - 5)
      fog.far = distance + haze
      figures.sun.castShadow = detailed
    },
    dispose() {
      scenery.dispose()
      figures.dispose()
      sky.geometry.dispose()
      sky.material.dispose()
    },
  }
}
