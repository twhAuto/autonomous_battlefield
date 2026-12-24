import { test, expect, battleId, battleFixture, factionId } from './fixtures'

function active(tick: number) {
  const base = battleFixture()
  return {
    ...base,
    status: 'running',
    currentTick: tick,
    result: null as typeof base.result | null,
    state: {
      ...base.state,
      tick,
      buildings: base.state.buildings.map(b => ({ ...b, health: 300 })),
      units: [
        {
          type: 'vanguard',
          id: 'a',
          factionId,
          health: 70,
          maxHealth: 70,
          range: 1,
          position: { x: (tick % 6) + 2, y: 5 },
          movedFrom: { x: (tick % 6) + 1, y: 5 },
        },
      ],
    },
  }
}

test('live 3D keeps the camera and settings through status refreshes, pause, gaps and the result', async ({
  page,
  api,
  isMobile,
}) => {
  let battle = active(1)
  let replays = 0
  let polls = 0
  page.on('request', request => {
    if (request.url().includes('/replay?')) replays++
  })
  await page.route(`**/v1/battles/${battleId}`, route => {
    polls++
    return route.fulfill({ json: battle })
  })
  await page.route(`**/v1/battles/${battleId}/{pause,resume}`, route => {
    battle.paused = route.request().url().endsWith('/pause')
    return route.fulfill({ json: battle })
  })
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  await page.goto(`/battles/${battleId}`)
  await expect(button('WATCH REPLAY')).toHaveCount(0)
  await expect(page.locator('canvas')).toHaveCount(0)
  await button('3D battlefield').click()
  const world = page.getByRole('region', { name: '3D battlefield' })
  const canvas = page.getByLabel('Battlefield camera')
  await expect(canvas).toBeVisible()
  await expect(world).toContainText('TICK 1')
  await expect(page.getByRole('slider')).toHaveCount(0)
  await canvas.evaluate(el => (el.dataset.initial = 'same'))
  await page.getByLabel('Unit detail').selectOption('low')
  await page.getByLabel('Lighting').selectOption('golden')
  const castle = page.getByRole('img', { name: /Amber · Castle/ })
  const location = () => castle.evaluate(el => el.style.transform)
  const initial = await location()
  await button('Zoom in').click()
  await expect.poll(location).not.toBe(initial)
  const zoomed = await location()
  const before = polls
  await expect.poll(() => polls).toBeGreaterThan(before)
  battle = active(2)
  await expect(world).toContainText('TICK 2')
  await expect.poll(location).toBe(zoomed)
  await button('PAUSE').click()
  await expect(world).toContainText('paused')
  await button('PLAY').click()
  await expect(world).toContainText('live')
  battle = active(8)
  await expect(world).toContainText('TICK 8')
  await expect(canvas).toHaveAttribute('data-initial', 'same')
  await expect.poll(location).toBe(zoomed)
  await expect(page.getByLabel('Lighting')).toHaveValue('golden')
  await expect(page.getByLabel('Unit detail')).toHaveValue('low')
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  if (!isMobile) {
    await button('Fullscreen').click()
    await expect(button('Exit fullscreen')).toBeVisible()
    await button('Exit fullscreen').click()
  }
  await button('2D tactical map').click()
  await expect(canvas).toHaveCount(0)
  await expect(page.getByText('HEX TACTICAL MAP · TICK 8')).toBeVisible()
  await button('3D battlefield').click()
  await expect(page.getByLabel('Unit detail')).toHaveValue('low')
  battle = { ...active(9), status: 'completed', result: battleFixture().result }
  await expect(button('WATCH REPLAY')).toBeVisible()
  await expect(world).toContainText('TICK 9')
  await button('Show results').click()
  await expect(page.getByRole('region', { name: 'After-action statistics' })).toBeVisible()
  await button('Show map').click()
  await expect(canvas).toBeVisible()
  await button('2D tactical map').click()
  await expect(page.getByText('HEX TACTICAL MAP · TICK 9')).toBeVisible()
  expect(replays).toBe(0)
  expect(api.writes).toEqual([])
  await button('WATCH REPLAY').click()
  await expect(page.getByRole('region', { name: 'Replay controls' })).toBeVisible()
  await expect(canvas).toHaveCount(0)
  await expect.poll(() => replays).toBeGreaterThan(0)
})

test('a live viewer recovers from graphics failure without losing updates or gaining owner controls', async ({
  page,
  api,
}) => {
  api.session = { enabled: true, authenticated: true, actor: { id: 'viewer', role: 'player', displayName: 'Viewer' } }
  let battle = active(3)
  await page.route(`**/v1/battles/${battleId}`, route => route.fulfill({ json: battle }))
  await page.goto(`/battles/${battleId}`)
  await page.getByRole('button', { name: '3D battlefield' }).click()
  const canvas = page.getByLabel('Battlefield camera')
  await expect(canvas).toBeVisible()
  await expect(page.getByRole('group', { name: 'Battle controls' })).toHaveCount(0)
  await canvas.dispatchEvent('webglcontextlost')
  await expect(page.getByText(/3D graphics unavailable/)).toBeVisible()
  await expect(canvas).toHaveCount(0)
  battle = active(4)
  await expect(page.getByText('HEX TACTICAL MAP · TICK 4')).toBeVisible()
  expect(api.writes).toEqual([])
})
