import { test, expect, battleFixture, factionId } from './fixtures'

test('staged Smooth Spectator plays the missing ticks, drains after the finish and keeps summaries on the map tick', async ({ page, api }) => {
  const base = battleFixture()
  let engine = 0
  let requests = 0
  function snapshot(id: string, tick: number) {
    return { ...base.state, battleId:id, tick, factions:base.state.factions.map(f=>({...f,gold:100+tick})),
      buildings:base.state.buildings.map(b=>({...b,health:300})),
      units:[{ id:'v', factionId, type:'vanguard', health:50, maxHealth:70, position:{x:tick+1,y:4},range:1 }] }
  }
  await page.route('**/v1/battles/*', route => {
    if (!api.created || !route.request().url().endsWith(api.created.id)) return route.fallback()
    const id=api.created.id
    return route.fulfill({json:{...base,id,currentTick:engine,state:snapshot(id,engine),
      status:engine===5?'completed':'running',result:engine===5?base.result:null}})
  })
  await page.route('**/v1/battles/*/spectator?*', route => {
    requests++
    const params = new URL(route.request().url()).searchParams
    const from=Number(params.get('fromTick'))
    const id=api.created!.id
    return route.fulfill({json:{battleId:id,attempt:Number(params.get('attempt')),
      states:Array.from({ length:engine-from+1 },(_,i)=>snapshot(id,from+i))}})
  })
  await page.goto('/battles/new')
  const smooth = page.getByRole('checkbox', { name: 'Smooth Spectator' })
  await expect(smooth).toBeChecked()
  await page.getByLabel('Tick duration').selectOption('250ms')
  await page.getByRole('button',{name:/DEPLOY COMBATANTS/}).click()
  const meter = page.getByRole('group',{name:'Smooth Spectator'})
  await expect(meter).toContainText('Viewing 0')
  expect(api.created).toMatchObject({tickDuration:'250ms'})
  expect(api.created).not.toHaveProperty('smooth')
  engine=4
  await expect(meter).toContainText('Engine 4')
  await expect(page.getByText('HEX TACTICAL MAP · TICK 1')).toBeVisible()
  await expect(page.getByRole('article',{name:'Amber'})).toContainText('Gold101')
  engine=5
  await expect(page.getByText('Playing the remaining ticks.')).toBeVisible()
  await expect(page.getByRole('region',{name:'After-action statistics'})).toHaveCount(0)
  await expect(page.getByText('HEX TACTICAL MAP · TICK 4')).toBeVisible()
  await expect(page.getByRole('region',{name:'After-action statistics'})).toBeVisible()
  expect(requests).toBe(1)
})

test('the Stage battle opt-out follows live updates and Go live cancels a pending batch', async ({page,api}) => {
  let tick=1
  let requested=false
  let release!: () => void
  const hold = new Promise<void>(resolve => { release = resolve })
  const base=battleFixture()
  await page.route('**/v1/battles/*',route=>{
    if(!api.created || !route.request().url().endsWith(api.created.id)) return route.fallback()
    const id=api.created.id
    return route.fulfill({json:{ ...base,id,currentTick:tick,status:'running',result:null,state:{ ...base.state,battleId:id,tick } }})
  })
  await page.route('**/v1/battles/*/spectator?*', async route => {
    requested=true
    await hold
    await route.abort()
  })
  await page.goto('/battles/new')
  await page.getByRole('checkbox',{name:'Smooth Spectator'}).uncheck()
  await page.getByRole('button',{name:/DEPLOY COMBATANTS/}).click()
  await expect(page.getByText('HEX TACTICAL MAP · TICK 1')).toBeVisible()
  tick=4
  await expect(page.getByText('HEX TACTICAL MAP · TICK 4')).toBeVisible()
  expect(requested).toBe(false)
  await page.getByRole('button',{name:'Smooth Spectator'}).click()
  await page.getByRole('button',{name:'3D battlefield'}).click()
  await expect(page.getByLabel('Battlefield camera')).toBeVisible()
  tick=9
  await expect(page.getByText('Buffering…')).toBeVisible()
  expect(requested).toBe(true)
  await expect(page.getByText('3D BATTLEFIELD · TICK 4')).toBeVisible()
  await page.getByRole('button',{name:'Go live'}).click()
  release()
  await expect(page.getByText('3D BATTLEFIELD · TICK 9')).toBeVisible()
})
