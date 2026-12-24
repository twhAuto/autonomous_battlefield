import { battleId, expect, test } from './fixtures'

test('replays Elo and carries the rating pool into battle results', async ({ page }) => {
  const controllers = [
    {
      type: 'model',
      profileId: 'claude-subscription-local',
      runtime: 'cli',
      modelIdentifier: 'opus',
      reasoningEffort: 'medium',
    },
    { type: 'scripted' },
    {
      type: 'model',
      profileId: 'gemini-subscription-local',
      runtime: 'cli',
      modelIdentifier: 'gemini-3.8-flash-medium',
    },
  ]
  const clean = {
    battleId: 'earlier',
    rulesVersion: '3',
    score: 1,
    fallback: false,
    sides: [
      { controller: 0, before: 1500, after: 1516 },
      { controller: 1, before: 1500, after: 1484 },
    ],
  }
  const fallback = {
    battleId,
    rulesVersion: '3',
    score: 0,
    fallback: true,
    sides: [
      { controller: 0, before: 1516, after: 1499.26 },
      { controller: 2, before: 1500, after: 1516.74 },
    ],
  }
  await page.route('**/v1/leagues', route => route.fulfill({ json: { leagues: [] } }))
  await page.route(/\/v1\/analytics(\?|$)/, route =>
    route.fulfill({
      json: {
        battles: 2,
        rulesVersion: '3',
        battlesWithFallback: 1,
        excludedForFallback: 0,
        sidesWithUnitStats: 0,
        models: [],
        factions: [],
        headToHead: [],
        units: [],
        upgrades: [],
        maps: [],
      },
    }),
  )
  await page.route('**/v1/analytics/elo*', route => {
    const params = new URL(route.request().url()).searchParams
    const include = params.get('excludeFallback') === 'false'
    const matches = include ? [clean, fallback] : [clean]
    const id = params.get('battleId')
    return route.fulfill({
      json: {
        controllers,
        selfPlay: 0,
        excludedForFallback: include ? 0 : 1,
        matches: id ? matches.filter(match => match.battleId === id) : matches,
      },
    })
  })
  await page.goto('/analytics?rulesVersion=all')
  const board = page.getByRole('region', { name: 'Elo leaderboard' })
  const toggle = page.getByLabel('Include battles with fallbacks')
  await expect(toggle).not.toBeChecked()
  await expect(board.getByRole('slider')).toBeDisabled()
  await toggle.click()
  await expect(toggle).toBeChecked()
  const slider = board.getByRole('slider')
  await expect(slider).toBeEnabled()
  const top = board.getByRole('row').nth(1)
  await expect(top).toContainText('gemini')
  await slider.press('Home')
  await expect(top).toContainText('opus')
  await slider.press('End')
  await expect(page.getByText('1500 → 1516.74 (+16.74)')).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await board.getByRole('link', { name: 'View battle →' }).click()
  const result = page.getByRole('region', { name: 'Elo changes' })
  await expect(result).toContainText('ALL RULES')
  await expect(result).toContainText('1500 → 1516.74 (+16.74)')
})
