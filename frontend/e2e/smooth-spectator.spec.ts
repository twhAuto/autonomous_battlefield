import { test, expect, battleFixture, factionId } from './fixtures'

test('staged Forward Planning plays the missing ticks, drains after the finish and keeps summaries on the map tick', async ({
  page,
  api,
}) => {
  const base = battleFixture()
  const engine = 5
  const tickMs = 500
  const playbackStart = Date.now()
  await page.clock.install({ time: playbackStart - 60_000 })
  let requests = 0
  function snapshot(id: string, tick: number) {
    return {
      ...base.state,
      battleId: id,
      tick,
      factions: base.state.factions.map(f => ({ ...f, gold: 100 + tick })),
      buildings: base.state.buildings.map(b => ({ ...b, health: 300 })),
      units: [
        { id: 'v', factionId, type: 'vanguard', health: 50, maxHealth: 70, position: { x: tick + 1, y: 4 }, range: 1 },
      ],
    }
  }
  await page.route('**/v1/battles/*', route => {
    if (!api.created || !route.request().url().endsWith(api.created.id)) return route.fallback()
    const id = api.created.id
    return route.fulfill({
      json: {
        ...base,
        id,
        currentTick: engine,
        state: snapshot(id, engine),
        status: 'completed',
        result: base.result,
        spectatorTickMs: tickMs,
      },
    })
  })
  await page.route('**/v1/battles/*/spectator?*', route => {
    requests++
    const params = new URL(route.request().url()).searchParams
    const from = Number(params.get('fromTick'))
    const id = api.created!.id
    return route.fulfill({
      json: {
        battleId: id,
        attempt: Number(params.get('attempt')),
        states: Array.from({ length: engine - from + 1 }, (_, i) => snapshot(id, from + i)),
      },
    })
  })
  await page.goto('/battles/new')
  await expect(page.getByRole('radio', { name: 'Forward Planning' })).toBeChecked()
  await page.getByLabel('Tick duration').selectOption(`${tickMs}ms`)
  // Let setup run normally, then hold each frame until its assertions finish.
  await page.clock.pauseAt(playbackStart)
  await page.getByRole('button', { name: /DEPLOY COMBATANTS/ }).click()
  const meter = page.getByRole('group', { name: 'Forward Planning' })
  await expect(meter).toContainText('Viewing 0')
  expect(api.created).toMatchObject({ tickDuration: '500ms', smoothSpectator: true })
  await expect(meter).toContainText('Engine 5')
  const results = page.getByRole('region', { name: 'After-action statistics' })
  const amber = page.getByRole('article', { name: 'Amber' })
  for (let tick = 1; tick < engine; tick++) {
    await page.clock.runFor(tickMs)
    await expect(page.getByText(`HEX TACTICAL MAP · TICK ${tick}`, { exact: true })).toBeVisible()
    await expect(amber).toContainText(`Gold${100 + tick}`)
    await expect(page.getByText('Playing the remaining ticks.')).toBeVisible()
    await expect(results).toHaveCount(0)
  }
  await page.clock.runFor(tickMs)
  await expect(results).toBeVisible()
  await page.reload()
  await expect(results).toBeVisible()
  expect(requests).toBe(1)
})

test('refresh restores paused playback, then 3D can skip to results without controlling the engine', async ({
  page,
  api,
}) => {
  const base = battleFixture()
  let finished = false
  const requests: number[] = []
  await page.route('**/v1/battles/*', route => {
    if (!api.created || !route.request().url().endsWith(api.created.id)) return route.fallback()
    const id = api.created.id
    const currentTick = finished ? 80 : 20
    return route.fulfill({
      json: {
        ...base,
        id,
        currentTick,
        state: { ...base.state, battleId: id, tick: currentTick },
        status: finished ? 'completed' : 'running',
        result: finished ? base.result : null,
        spectatorTickMs: 500,
      },
    })
  })
  await page.route('**/v1/battles/*/spectator?*', route => {
    const from = Number(new URL(route.request().url()).searchParams.get('fromTick'))
    const battleId = api.created!.id
    requests.push(from)
    const states = Array.from({ length: 8 }, (_, i) => ({ ...base.state, battleId, tick: from + i }))
    return route.fulfill({ json: { battleId, attempt: 1, states } })
  })
  await page.goto('/battles/new')
  await page.getByLabel('Tick duration').selectOption('500ms')
  await page.getByRole('button', { name: /DEPLOY COMBATANTS/ }).click()
  const controls = page.getByRole('group', { name: 'Forward Planning' })
  const button = (name: string) => controls.getByRole('button', { name, exact: true })
  const speed = controls.getByLabel('Playback speed')
  await expect(controls).toContainText('Viewing 1')
  await button('Pause playback').click()
  const tick = Number(await controls.locator('b').first().innerText())
  await speed.selectOption('2')
  await expect(button('Go live')).toBeVisible()
  finished = true
  await expect(controls).toContainText('Engine 80')
  await expect(button('Skip to results')).toBeVisible()
  await expect(controls).toContainText(`Viewing ${tick}`)
  await page.reload()
  await expect(button('Resume playback')).toBeVisible()
  await expect(speed).toHaveValue('2')
  expect(requests.at(-1)).toBe(tick)
  await page.getByRole('button', { name: '3D battlefield' }).click()
  await expect(page.getByText(`3D BATTLEFIELD · TICK ${tick}`, { exact: true })).toBeVisible()
  await button('Resume playback').click()
  await expect(controls).not.toContainText(`Viewing ${tick}`)
  await button('Skip to results').click()
  const results = page.getByRole('region', { name: 'After-action statistics' })
  await expect(results).toBeVisible()
  await page.reload()
  await expect(results).toBeVisible()
  expect(api.writes).toEqual(['POST /v1/battles'])
})

test('Normal follows live updates and Go live cancels a pending batch', async ({ page, api }) => {
  let tick = 1
  let requested = false
  let release!: () => void
  const hold = new Promise<void>(resolve => {
    release = resolve
  })
  const base = battleFixture()
  await page.route('**/v1/battles/*', route => {
    if (!api.created || !route.request().url().endsWith(api.created.id)) return route.fallback()
    const id = api.created.id
    return route.fulfill({
      json: {
        ...base,
        id,
        currentTick: tick,
        status: 'running',
        result: null,
        state: { ...base.state, battleId: id, tick },
      },
    })
  })
  await page.route('**/v1/battles/*/spectator?*', async route => {
    requested = true
    await hold
    await route.abort()
  })
  await page.goto('/battles/new')
  await page.getByLabel('Tick duration').selectOption('2s')
  await page.getByRole('radio', { name: 'Normal' }).check()
  await expect(page.getByRole('radio', { name: 'Forward Planning' })).not.toBeChecked()
  await expect(page.getByLabel('Tick duration')).toHaveValue('2s')
  await page.getByRole('button', { name: /DEPLOY COMBATANTS/ }).click()
  await expect(page.getByText('HEX TACTICAL MAP · TICK 1')).toBeVisible()
  expect(api.created).toMatchObject({ smoothSpectator: false, tickDuration: '2s' })
  tick = 4
  await expect(page.getByText('HEX TACTICAL MAP · TICK 4')).toBeVisible()
  expect(requested).toBe(false)
  await page.getByRole('button', { name: 'Buffered playback' }).click()
  await page.getByRole('button', { name: '3D battlefield' }).click()
  await expect(page.getByLabel('Battlefield camera')).toBeVisible()
  tick = 9
  await expect(page.getByText('Buffering…')).toBeVisible()
  expect(requested).toBe(true)
  await expect(page.getByText('3D BATTLEFIELD · TICK 4')).toBeVisible()
  await page.getByRole('button', { name: 'Go live' }).click()
  release()
  await expect(page.getByText('3D BATTLEFIELD · TICK 9')).toBeVisible()
})
