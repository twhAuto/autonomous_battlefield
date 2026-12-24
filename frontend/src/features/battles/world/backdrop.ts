import {
  DepthTexture,
  Mesh,
  PlaneGeometry,
  ShaderMaterial,
  ShadowMaterial,
  WebGLRenderTarget,
  type Camera,
  type Scene,
  type WebGLRenderer,
} from 'three'

// Cache both color and depth between camera changes. A unit behind a tree or
// a ridge stays occluded even though only the moving layer renders each tick.
export function backdrop(actors: Scene, surface: PlaneGeometry) {
  const cache = new WebGLRenderTarget(1, 1, { depthTexture: new DepthTexture(1, 1) })
  const screen = new Mesh(
    new PlaneGeometry(2, 2),
    new ShaderMaterial({
      uniforms: { image: { value: cache.texture }, depth: { value: cache.depthTexture } },
      vertexShader: `
      varying vec2 texCoord;
      void main() {
        texCoord = uv;
        gl_Position = vec4(position.xy, 0.0, 1.0);
      }`,
      fragmentShader: `
      varying vec2 texCoord;
      uniform sampler2D image, depth;
      void main() {
        gl_FragDepth = texture2D(depth, texCoord).r;
        gl_FragColor = texture2D(image, texCoord);
        #include <colorspace_fragment>
      }`,
    }),
  )
  screen.frustumCulled = false
  screen.renderOrder = -1
  // Share the landscape geometry so moving shadows follow the slopes.
  const shadows = new Mesh(
    surface,
    new ShadowMaterial({
      opacity: 0.51,
      color: '#1c2031',
      depthWrite: false,
      polygonOffset: true,
      polygonOffsetFactor: -1,
      polygonOffsetUnits: -1,
    }),
  )
  shadows.receiveShadow = true
  actors.add(screen, shadows)
  return {
    shadows,
    resize: (width: number, height: number) => cache.setSize(width, height),
    draw(renderer: WebGLRenderer, scene: Scene, camera: Camera) {
      renderer.setRenderTarget(cache)
      renderer.render(scene, camera)
      renderer.setRenderTarget(null)
    },
    dispose() {
      cache.dispose()
      screen.material.dispose()
      screen.geometry.dispose()
      shadows.material.dispose()
    },
  }
}
