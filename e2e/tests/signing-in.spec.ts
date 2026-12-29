import { expect, links, password, row, screen, test } from './shopcom.ts'

test('signs in with the right password only, and stays signed in', async ({ page }) => {
  await page.goto('/plan')
  const field = page.getByLabel('Password', { exact: true })
  const button = page.getByRole('button', { name: /sign in/i })

  await field.fill('not-the-password')
  await button.click()
  await expect(field).toHaveAttribute('aria-invalid', 'true')
  await expect(screen(page, /buying plan/i)).toBeHidden()

  await field.fill(password)
  await button.click()
  await expect(screen(page, /buying plan/i)).toBeVisible() // where the visit was going

  await page.reload()
  await expect(screen(page, /buying plan/i)).toBeVisible()
})

test('signing out leaves nothing behind on the device', async ({ page, api }) => {
  await api.signIn()
  await api.add(links.plug)
  await page.goto('/')
  await expect(row(page, /Tapo P110/)).toBeVisible()

  await page.getByRole('navigation').getByRole('link', { name: /settings/i }).click()
  await page.getByRole('button', { name: /sign out/i }).click()
  await expect(page.getByLabel('Password', { exact: true })).toBeVisible()
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain('Tapo')

  await page.goto('/')
  await expect(page.getByLabel('Password', { exact: true })).toBeVisible()
  await expect(row(page, /Tapo P110/)).toBeHidden()
})

test('offers Google in place of the password when the server says so', async ({ page, context }) => {
  // Google itself is played by the tests of internal/api.
  await context.route('**/api/session', (route) => route.fulfill({ json: { authenticated: false, method: 'google' } }))
  await page.goto('/plan?google=refused')
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByRole('link', { name: /google/i })).toHaveAttribute('href', '/api/session/google?to=%2Fplan')
  await expect(page.getByLabel('Password', { exact: true })).toBeHidden()
})
