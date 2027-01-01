import { test, expect } from './fixtures'

// The development server keeps the file name; a build adds a hash before the extension.
const backdrop = /\/login-backdrop[^/]*\.webp/

test.beforeEach(({ api }) => {
  api.session = { enabled: true, authenticated: false, actor: { id: '', role: '' } }
})

test('the sign-in form is shown over its picture', async ({ page }) => {
  const picture = page.waitForResponse(backdrop)
  await page.goto('/')
  const response = await picture
  expect(response.ok()).toBe(true)
  // The development server answers a missing file with the app's HTML and status 200, so
  // decode the picture to prove that it loaded.
  const width = await page.evaluate(async source => {
    const image = new Image()
    image.src = source
    await image.decode()
    return image.naturalWidth
  }, response.url())
  expect(width).toBe(1600)
  await expect(page.getByRole('heading', { name: 'Identify commander.' })).toBeVisible()
  await expect(page.getByRole('main')).toHaveCSS('background-image', backdrop)
  await expect(page.getByLabel('Username')).toBeVisible()
  await expect(page.getByLabel('Password')).toBeVisible()
  await expect(page.getByRole('button', { name: /ENTER COMMAND POST/ })).toBeVisible()
})

test('the sign-in form works when its picture does not load', async ({ page }) => {
  await page.route(backdrop, route => route.abort())
  const blocked = page.waitForEvent('requestfailed', request => backdrop.test(request.url()))
  await page.goto('/')
  await blocked
  const username = page.getByLabel('Username')
  const password = page.getByLabel('Password')
  await username.fill('commander')
  await password.fill('example-password')
  await expect(username).toHaveValue('commander')
  await expect(password).toHaveValue('example-password')
  await expect(page.getByRole('button', { name: /ENTER COMMAND POST/ })).toBeVisible()
  await expect(page.getByRole('button', { name: /ENTER COMMAND POST/ })).toBeEnabled()
})

test('the picture is not fetched for someone who is already signed in', async ({ page, api }) => {
  api.session = { enabled: true, authenticated: true, actor: { id: 'admin', role: 'admin' } }
  const requested: string[] = []
  page.on('request', request => requested.push(request.url()))
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Main menu' })).toBeVisible()
  expect(requested.filter(url => backdrop.test(url))).toEqual([])
})
