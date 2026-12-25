import { expect, kr, links, row, screen, test } from './shopcom.ts'

test.beforeEach(async ({ api, page }) => {
  await api.signIn()
  await page.goto('/')
})

test('adds a link and finds the same product at other shops', async ({ page, api }) => {
  await page.getByLabel(/product link/i).fill(links.card)
  await page.getByRole('button', { name: 'Add', exact: true }).click()

  const card = row(page, /SanDisk High Endurance/)
  await expect(card).toBeVisible()
  // The best price moves to the cheapest shop by itself, once that has been found.
  await expect(card).toContainText('Computersalg')
  await expect(kr(card, '292,00')).toBeVisible()

  await card.getByRole('link', { name: /SanDisk/ }).click()
  await expect(screen(page, /SanDisk/)).toBeVisible()
  for (const [shop, price] of [
    ['Computersalg', '292,00'],
    ['Power', '329,00'],
    ['Proshop', '351,00'],
  ] as const) {
    const offer = page.getByRole('listitem').filter({ has: page.getByRole('heading', { name: shop }) })
    await expect(kr(offer, price)).toBeVisible()
    await expect(offer.getByRole('link', { name: /open/i })).toHaveAttribute('href', /^https:/)
  }

  // The same link again is not a second item.
  await page.goBack()
  await page.getByLabel(/product link/i).fill(`${links.card}?utm_source=share`)
  await page.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(page.getByText(/already on your list/i)).toBeVisible()
  expect(await api.items()).toHaveLength(1)
})

test('says so when the text is not a link', async ({ page, api }) => {
  const field = page.getByLabel(/product link/i)
  await field.fill('a new memory card')
  await field.press('Enter')
  await expect(field).toHaveAttribute('aria-invalid', 'true')
  expect(await api.items()).toHaveLength(0)
})

test('offers to add by hand when a shop refuses to be read', async ({ page }) => {
  await page.getByLabel(/product link/i).fill(links.blocked)
  await page.getByRole('button', { name: 'Add', exact: true }).click()

  const refused = page.locator('li').filter({ hasText: 'elgiganten.dk' })
  await refused.getByRole('button', { name: /by hand/i }).click()

  const form = page.getByRole('dialog')
  // The link already gives away the shop and most of the name.
  await expect(form.getByLabel('Shop', { exact: true })).toHaveValue(/elgiganten/i)
  await expect(form.getByLabel('Product', { exact: true })).toHaveValue(/logitech g915/i)
  await form.getByLabel(/^price/i).fill('1299,95')
  await form.getByRole('button', { name: /^add/i }).click()

  await expect(form).toBeHidden()
  await expect(refused).toBeHidden()
  const keyboard = row(page, /logitech g915/i)
  await expect(kr(keyboard, '1.299,95')).toBeVisible()
  await expect(keyboard).toContainText('Elgiganten')
})

test('takes a price by hand for AliExpress, planned on its own', async ({ page, api }) => {
  const { id } = await api.add(links.camera)
  await page.goto(`/items/${id}`)
  await page.getByRole('button', { name: /enter price/i }).click()
  const form = page.getByRole('dialog')
  await form.getByLabel(/^price/i).fill('89,5')
  await form.getByRole('button', { name: /save/i }).click()
  await expect(form).toBeHidden()
  await expect(kr(page.getByRole('listitem').filter({ hasText: 'AliExpress' }), '89,50')).toBeVisible()

  await page.goto('/plan')
  await expect(kr(page.getByRole('region', { name: /aliexpress/i }), '89,50')).toBeVisible()
})

test('asks which Bambu Lab variant it is', async ({ page, api }) => {
  await api.add(links.filament)
  await page.reload()
  await row(page, /PLA Basic/).getByRole('link', { name: /variant/i }).click()

  const picker = page.getByRole('dialog')
  await expect(picker.getByRole('listitem')).toHaveCount(6)
  await picker.getByRole('button', { name: /cobalt blue/i }).click()
  await expect(picker).toBeHidden()
  await expect(page.getByRole('main')).toContainText(/cobalt blue/i)
  // 24.15 euro at 7.4604.
  await expect(kr(page.getByRole('listitem').filter({ hasText: 'Bambu Lab' }), '180,17')).toBeVisible()

  // Shipping is 10 euro below 55.
  await page.goto('/plan')
  const own = page.getByRole('region', { name: /bambu lab/i })
  await expect(kr(own, '74,60')).toBeVisible()
  await expect(kr(own, '254,77')).toBeVisible()
})
