import {
  BackSide,
  BoxGeometry,
  Color,
  DirectionalLight,
  Fog,
  HemisphereLight,
  Mesh,
  ShaderMaterial,
  Vector3,
  type Scene,
  type Texture,
} from 'three'
import type { Lighting } from './settings'
import type { Terrain } from './terrain'

// View direction keeps clouds and sunlight on the horizon as the camera moves.
function skyDome(noise: Texture) {
  const material = new ShaderMaterial({
    side: BackSide,
    depthWrite: false,
    depthTest: false,
    uniforms: {
      sky: { value: new Color() },
      horizon: { value: new Color() },
      cloudTint: { value: new Color() },
      sun: { value: new Vector3() },
      grain: { value: noise },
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
      uniform vec3 sun, sky, horizon, cloudTint;
      uniform sampler2D grain;
      float cloud(vec2 p) {
        vec2 uv = p / 256.0;
        float f = texture2D(grain, uv).r * .51
                + texture2D(grain, uv*2.13 + .31).r * .27
                + texture2D(grain, uv*4.34 + .12).r * .14
                + texture2D(grain, uv*9.19 + .75).r * .08;
        return smoothstep(.702, .816, f);
      }
      void main() {
        vec3 ray = normalize(direction);
        float elevation = max(ray.y, 0.);
        float glow = max(dot(ray, sun), 0.);
        float haze = exp(-elevation * 5.8);
        vec3 color = mix(sky, horizon, haze);
        // Directional sampling holds the cloud field still while orbiting.
        vec2 p = 2.3 * ray.xz / (elevation + .09);
        float cover = cloud(p);
        float edge = cloud(p + sun.xz * .45);
        vec3 under = mix(sky, horizon, .54);
        vec3 lit = mix(under, cloudTint, .56 + .44 * (1.-edge));
        color = mix(color, lit, .87 * cover * smoothstep(.042,.2,elevation));
        float halo = .28*pow(glow,9.) + .77*pow(glow,138.) + 1.68*pow(glow,1900.);
        color += cloudTint * halo * (1.-.46*cover);
        float disc = smoothstep(.99978, .99986, glow);
        gl_FragColor = vec4(mix(color, vec3(1.,1.,.91), disc), 1.);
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
  const ambient = new HemisphereLight(0xffffff, 0xffffff, 1.49)
  const fill = new DirectionalLight()
  scene.add(sun, sun.target, ambient, fill, fill.target)
  sun.castShadow = true
  sun.target.position.set(cx, 0, cz)
  const shadow = sun.shadow
  shadow.mapSize.setScalar(style.shadowSize)
  shadow.autoUpdate = !fixed
  shadow.normalBias = fixed ? 0.034 : 0.011
  shadow.bias = fixed ? -0.00026 : -0.00008
  Object.assign(shadow.camera, { left: -extent, right: extent, top: extent, bottom: -extent, far: extent * 4 })
  shadow.camera.updateProjectionMatrix()
  const offset = new Vector3()
  return {
    refreshShadow() {
      shadow.needsUpdate = true
    },
    // Fit the moving shadow map to the part of the field the spectator
    // can see. Quantize its center so a small pan doesn't slide the shadows.
    focus(target: Vector3, distance: number, detailed: boolean) {
      sun.castShadow = detailed
      if (!detailed) return
      const radius = Math.min(extent, Math.max(9, distance * 1.86))
      const step = (2 * radius) / style.shadowSize
      sun.target.position.copy(target).divideScalar(step).round().multiplyScalar(step)
      sun.position.copy(sun.target.position).add(offset)
      if (shadow.camera.right === radius) return
      Object.assign(shadow.camera, { left: -radius, right: radius, top: radius, bottom: -radius })
      shadow.camera.updateProjectionMatrix()
    },
    apply(preset: Lighting) {
      offset.fromArray(preset.direction).setLength(extent * 2)
      sun.position.copy(offset).add(sun.target.position)
      fill.color.set(preset.ambient)
      fill.position.set(-preset.direction[0], 0.4, -preset.direction[2])
      fill.intensity = preset.fill
      sun.color.set(preset.sunlight)
      sun.intensity = preset.intensity
      ambient.color.set(preset.ambient)
      ambient.groundColor.set(preset.bounce)
      shadow.needsUpdate = true
    },
    dispose() {
      scene.remove(sun, sun.target, ambient, fill, fill.target)
      shadow.dispose()
    },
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
    refreshScenery: scenery.refreshShadow,
    apply(preset: Lighting) {
      scenery.apply(preset)
      figures.apply(preset)
      const { uniforms } = sky.material
      uniforms.sky.value.set(preset.sky)
      uniforms.horizon.value.set(preset.horizon)
      uniforms.cloudTint.value.set(preset.cloud)
      uniforms.sun.value.fromArray(preset.direction).normalize()
      fog.color.set(preset.horizon)
      haze = preset.haze
    },
    focus(target: Vector3, distance: number, detailed: boolean) {
      fog.near = Math.max(2, distance - 8)
      fog.far = distance + haze
      figures.focus(target, distance, detailed)
    },
    dispose() {
      scenery.dispose()
      figures.dispose()
      sky.removeFromParent()
      sky.geometry.dispose()
      sky.material.dispose()
    },
  }
}
