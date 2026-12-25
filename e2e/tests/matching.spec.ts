import { expect, kr, links, row, test } from './shopcom.ts'

// Power sells a cable that may be the same one: no barcode or part number says so.
test.beforeEach(async ({ api, page }) => {
  await api.signIn()
  await api.add(links.cable)
  await page.goto('/')
  await expect(kr(row(page, /Anker/), '119,00')).toBeVisible() // a guess is not used
  await row(page, /Anker/).getByRole('link', { name: /check/i }).click()
  await expect(page.getByRole('region', { name: /prices/i }).or(page.locator('#prices'))).not.toContainText('Power')
})

test('uses a suggested price once it is confirmed', async ({ page }) => {
  await page.getByRole('button', { name: /^same product/i }).click()
  await expect(kr(page.locator('#prices').getByRole('listitem').filter({ hasText: 'Power' }), '99,00')).toBeVisible()
  await page.goto('/')
  await expect(kr(row(page, /Anker/), '99,00')).toBeVisible()
})

test('remembers a rejected suggestion', async ({ page, api }) => {
  const same = page.getByRole('button', { name: /^same product/i })
  await page.getByRole('button', { name: /^not the same/i }).click()
  await expect(same).toBeHidden()

  await page.getByRole('button', { name: /search again/i }).click()
  await api.searched()
  await page.reload()
  await expect(kr(page.locator('#prices'), '119,00')).toBeVisible()
  await expect(same).toBeHidden()
  await page.goto('/')
  await expect(kr(row(page, /Anker/), '119,00')).toBeVisible()
})
