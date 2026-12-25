import { type Page } from '@playwright/test'
import { expect, kr, links, quantityOf, row, screen, test } from './shopcom.ts'

/** The card of one shop in the plan or the history. */
const order = (page: Page, shop: string) =>
  page.getByRole('article').filter({ has: page.getByRole('heading', { name: shop, exact: true }) })

test.beforeEach(async ({ api }) => {
  await api.signIn()
  await api.add(links.card)
  await api.add(links.plug)
})

// The plug is cheapest at Power and the card at Computersalg, which costs 509 kr. with
// shipping. Both at Computersalg reach its free shipping, at 400 kr., and cost 431.
test('finds the cheapest total, counting free shipping', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('navigation').getByRole('link', { name: /plan/i }).click()

  await expect(page.getByRole('article')).toHaveCount(1)
  const only = order(page, 'Computersalg')
  await expect(kr(only, '292,00')).toBeVisible()
  await expect(kr(only, '139,00')).toBeVisible()
  await expect(kr(only, '431,00')).toBeVisible()
  await expect(only).toContainText(/free/i)
  // The other ways, and what this one saves.
  await expect(kr(page.getByRole('main'), '509,00')).toBeVisible()
  await expect(kr(page.getByRole('main'), '78')).toBeVisible()
})

test('moves an order to the history, and back again', async ({ page }) => {
  await page.goto('/plan')
  const buy = order(page, 'Computersalg').getByRole('button', { name: /purchased/i })

  await test.step('undo at once', async () => {
    await buy.click()
    await expect(order(page, 'Computersalg')).toBeHidden()
    await page.getByRole('button', { name: 'Undo', exact: true }).click()
    await expect(kr(order(page, 'Computersalg'), '431,00')).toBeVisible()
  })

  await test.step('it is in the history with what was paid', async () => {
    await buy.click()
    await expect(order(page, 'Computersalg')).toBeHidden()
    await page.getByRole('navigation').getByRole('link', { name: /history/i }).click()
    const bought = order(page, 'Computersalg')
    await expect(kr(bought, '431,00')).toBeVisible()
    await expect(kr(row(bought, /SanDisk/), '292,00')).toBeVisible()
    await expect(kr(row(bought, /Tapo/), '139,00')).toBeVisible()
    await page.getByRole('navigation').getByRole('link', { name: /^list/i }).click()
    await expect(screen(page, /list/i)).toBeVisible()
    await expect(row(page, /SanDisk/)).toBeHidden()
  })

  await test.step('undo from the history', async () => {
    await page.goto('/history')
    const undone = page.waitForResponse((response) => response.request().method() === 'DELETE')
    await order(page, 'Computersalg').getByRole('button', { name: /undo/i }).click()
    await expect(order(page, 'Computersalg')).toBeHidden()
    expect((await undone).ok()).toBe(true)
    await page.goto('/')
    await expect(row(page, /SanDisk/)).toBeVisible()
    await expect(row(page, /Tapo/)).toBeVisible()
  })
})

test('records nothing when the plan on screen is an old one', async ({ page, api }) => {
  await page.goto('/plan')
  const buy = order(page, 'Computersalg').getByRole('button', { name: /purchased/i })
  await expect(buy).toBeVisible()
  // On another device, two cards are needed now.
  const card = (await api.items()).find(({ name }) => name.includes('SanDisk'))
  await api.change(card?.id ?? 0, { quantity: 2 })

  await buy.click()
  await expect(page.getByRole('alert')).toContainText(/plan has changed/i)
  await expect(kr(order(page, 'Computersalg'), '723,00')).toBeVisible()
  expect(await api.items()).toHaveLength(2)

  await buy.click()
  await expect(order(page, 'Computersalg')).toBeHidden()
  await expect(page.getByRole('alert')).toBeHidden()
  await page.goto('/history')
  await expect(kr(order(page, 'Computersalg'), '723,00')).toBeVisible()
})

test('follows a shipping rule that is changed in the settings', async ({ page }) => {
  await page.goto('/settings')
  await page.getByRole('button', { name: /edit.*computersalg/i }).click()
  const form = page.getByRole('dialog')
  await form.getByLabel(/costs/i).fill('149')
  await form.getByLabel(/free/i).fill('')
  await form.getByRole('button', { name: /save/i }).click()
  await expect(form).toBeHidden()
  await expect(kr(row(page, /Computersalg/), '149')).toBeVisible()

  // Now everything at Power is cheapest: 329 + 129 + 39 in shipping.
  await page.getByRole('navigation').getByRole('link', { name: /plan/i }).click()
  await expect(kr(order(page, 'Power'), '497,00')).toBeVisible()
  await expect(page.getByRole('article')).toHaveCount(1)
})

test('counts the quantity, and leaves out what is for later or sold out', async ({ page, api }) => {
  await api.add(links.soldOut)
  await page.goto('/')
  const quantity = await quantityOf(row(page, /Tapo/))
  await quantity.getByRole('button', { name: /more/i }).click()
  await expect(quantity.getByRole('textbox')).toHaveValue('2')
  await row(page, /SanDisk/).getByRole('button', { name: /later/i }).click()
  await expect(row(page, /SanDisk/).getByRole('button', { name: /buy now/i })).toBeVisible()

  await page.getByRole('navigation').getByRole('link', { name: /plan/i }).click()
  // 2 × 129 + 39 in shipping.
  await expect(kr(order(page, 'Power'), '297,00')).toBeVisible()
  await expect(page.getByRole('article')).toHaveCount(1)
  await expect(row(page, /Raspberry Pi 5/)).toContainText(/out of stock/i)
})

test('keeps a change when the page is left right after it', async ({ page, api }) => {
  await page.goto('/plan')
  await order(page, 'Computersalg').getByRole('button', { name: /purchased/i }).click()
  await expect(page.getByRole('button', { name: 'Undo', exact: true })).toBeVisible()
  await page.goto('/history')
  // The answer is held back, so the page is certain to be gone before it comes.
  await page.context().route('**/api/purchases/*', async (route) => {
    await new Promise((resolve) => setTimeout(resolve, 500))
    await route.continue()
  })
  await order(page, 'Computersalg').getByRole('button', { name: /undo/i }).click()
  await page.goto('about:blank')
  await expect.poll(async () => (await api.items()).some((item) => /SanDisk/.test(item.name))).toBe(true)
})
