import { test, expect, battleId, battleFixture, factionId, rivalId } from './fixtures'

test('3D shares playback and restores the current 2D tick on context loss', async ({ page, api, isMobile }) => {
  const battle = battleFixture()
  const frames = Array.from({ length: 90 }, (_, tick) => {
    const position = { x: 2 + (tick % 3), y: 3 }
    const unit = { type: 'vanguard', factionId, id: 'a', position, health: 50, maxHealth: 70, range: 1 }
    const target = { x: 6, y: 3 }
    return {
      tick,
      state: {
        ...battle.state,
        tick,
        units: [
          { ...unit, movedFrom: { x: position.x - 1, y: 3 } },
          {
            ...unit,
            id: 'b',
            factionId: rivalId,
            type: 'ranger',
            position: target,
            range: 3,
            attackTargetId: 'a',
            attackOutcome: 'hit',
            attackTargetPosition: position,
          },
        ],
      },
      events: [],
    }
  })
  await page.route('**/replay?tick=*', route =>
    route.fulfill({
      json: {
        battleId,
        attempt: 1,
        fromTick: 0,
        toTick: 89,
        nextTick: null,
        finalTick: 89,
        frames,
      },
    }),
  )
  await page.goto(`/battles/${battleId}`)
  const button = (name: string) => page.getByRole('button', { name, exact: true })
  await button('WATCH REPLAY').click()
  await expect(page.getByText('HEX TACTICAL MAP · TICK 0')).toBeVisible()
  await expect(button('Fullscreen')).toHaveCount(1)
  const speed = page.getByRole('combobox', { name: 'Speed' })
  await speed.selectOption('2')
  await button('Next tick').click()
  const castle = page.waitForResponse(response => response.url().endsWith('/buildings/castle.glb'))
  const ranger = page.waitForResponse(response => response.url().endsWith('/ranger.glb'))
  const model = page.waitForResponse(response => response.url().endsWith('/vanguard.glb'))
  await button('3D battlefield').click()
  const canvas = page.getByLabel('Battlefield camera')
  await expect(canvas).toBeVisible()
  await expect(page.getByText('3D BATTLEFIELD · TICK 1')).toBeVisible()
  const unit = page.getByRole('img', { name: 'Amber · Vanguard · HP 50/70 · (3, 3)' })
  const location = () => unit.evaluate(el => el.style.transform)
  const original = await location()
  const lighting = page.getByRole('combobox', { name: 'Lighting' })
  await expect(lighting).toHaveValue('afternoon')
  await button('Ground view').click()
  await expect.poll(location).not.toEqual(original)
  const close = await location()
  const detail = page.getByRole('combobox', { name: 'Unit detail' })
  await expect(detail.locator('option')).toHaveText(['High', 'Low'])
  await expect(detail).toHaveValue('high')
  expect((await model).ok()).toBe(true)
  expect((await ranger).ok()).toBe(true)
  expect((await castle).ok()).toBe(true)
  await expect(page.getByText('Loading 3D models…')).toBeHidden()
  await expect(page.getByText(/Vanguard model unavailable/)).toHaveCount(0)
  await detail.selectOption('low')
  await expect.poll(location).toEqual(close)
  await detail.selectOption('high')
  await lighting.selectOption('golden')
  await expect.poll(location).toEqual(close)
  await lighting.selectOption('dawn')
  await expect(page.getByRole('slider')).toHaveValue('1')
  await expect.poll(location).toEqual(close)
  await button('Markers').click()
  await expect(page.locator('.replay-world__labels')).toBeHidden()
  await button('Markers').click()
  await button('Fit battlefield').click()
  await expect.poll(location).toEqual(original)
  await button('Zoom in').click()
  await expect.poll(location).not.toEqual(original)
  await button('Fit battlefield').click()
  await expect.poll(location).toEqual(original)
  await canvas.press('ArrowRight')
  await expect.poll(location).not.toEqual(original)
  await expect.poll(() => canvas.evaluate(el => el.clientHeight)).toBeLessThan(page.viewportSize()!.height)
  expect((await canvas.boundingBox())!.height).toBeGreaterThan(250)
  if (!isMobile) {
    await button('Fullscreen').click()
    await expect(button('Exit fullscreen')).toBeVisible()
    await button('Exit fullscreen').click()
  }
  await detail.selectOption('low')
  await button('PLAY').click()
  await expect(page.getByRole('slider')).not.toHaveValue('1')
  await button('2D tactical map').click()
  await button('PAUSE').click()
  await expect(canvas).toHaveCount(0)
  await expect(speed).toHaveValue('2')
  await page.getByRole('slider').fill('4')
  await page.route('**/vanguard.glb', route => route.abort())
  await button('3D battlefield').click()
  await expect(page.getByText('3D BATTLEFIELD · TICK 4')).toBeVisible()
  await expect(lighting).toHaveValue('dawn')
  await expect(detail).toHaveValue('low')
  await expect(page.getByText(/Vanguard model unavailable/)).toHaveCount(0)
  await detail.selectOption('high')
  await expect(page.getByText(/Vanguard model unavailable/)).toBeVisible()
  await expect(canvas).toBeVisible()
  await canvas.dispatchEvent('webglcontextlost')
  await expect(page.getByText(/3D graphics unavailable/)).toBeVisible()
  await expect(page.getByText('HEX TACTICAL MAP · TICK 4')).toBeVisible()
  await expect(speed).toHaveValue('2')
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect(api.writes).toEqual([])
})

test('a browser without WebGL keeps replay controls usable', async ({ page }) => {
  await page.addInitScript(() => {
    const getContext = HTMLCanvasElement.prototype.getContext
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, type: string, ...args: unknown[]) {
      return type === 'webgl2' ? null : Reflect.apply(getContext, this, [type, ...args])
    }
  })
  await page.goto(`/battles/${battleId}`)
  await page.getByRole('button', { name: 'WATCH REPLAY' }).click()
  await page.getByRole('button', { name: '3D battlefield' }).click()
  await expect(page.getByText(/3D graphics unavailable/)).toBeVisible()
  await page.getByRole('button', { name: 'Next tick' }).click()
  await expect(page.getByText('HEX TACTICAL MAP · TICK 1')).toBeVisible()
})
