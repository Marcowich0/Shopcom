import type { Browser, Page } from '@playwright/test'
import { expect, kr, links, order, row, screen, test } from './shopcom.ts'

test.beforeEach(async ({ api }) => {
  await api.signIn()
  const card = await api.add(links.card, { quantity: 2 })
  const plug = await api.add(links.plug)
  for (const { id } of [card, plug]) await api.change(id, { buyer: 'company' })
})

/** Shares the order from Computersalg, and returns the link. */
async function share(page: Page): Promise<string> {
  await page.goto('/plan')
  await order(page, 'Computersalg').getByRole('button', { name: 'Share', exact: true }).click()
  const link = await page.getByRole('dialog').getByLabel('Link', { exact: true }).inputValue()
  await page.keyboard.press('Escape')
  return link
}

/** A browser that has never been signed in, as the person who gets the link has. */
async function stranger(browser: Browser, baseURL: string | undefined): Promise<Page> {
  return (await browser.newContext({ baseURL: baseURL ?? '' })).newPage()
}

test('someone without a login can buy a shared order, and sees nothing else', async ({ page, browser, baseURL }) => {
  const link = await share(page)
  const theirs = await stranger(browser, baseURL)
  await theirs.goto(link)

  await expect(screen(theirs, /Computersalg/)).toBeVisible()
  const card = row(theirs, /SanDisk/)
  await expect(card).toContainText('Quantity: 2')
  await expect(kr(card, '584,00')).toBeVisible()
  await expect(card.getByRole('link', { name: /open/i })).toHaveAttribute('href', /^https:\/\/www\.(computersalg|csmegastore)\.dk\//)
  await expect(card.locator('img')).toHaveJSProperty('complete', true)
  await expect.poll(() => card.locator('img').evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0)
  await expect(row(theirs, /Tapo/)).toContainText('Quantity: 1')
  await expect(kr(theirs.getByRole('main'), '723,00')).toBeVisible()

  await expect(theirs.getByRole('navigation')).toHaveCount(0)
  for (const path of ['items', 'plan', 'shares', 'purchases', 'settings', 'images/1']) {
    expect((await theirs.request.get(`/api/${path}`)).status(), path).toBe(401)
  }
  expect(await theirs.evaluate(async () => (await navigator.serviceWorker.getRegistrations()).length)).toBe(0)
  await theirs.goto('/')
  await expect(theirs.getByLabel('Password', { exact: true })).toBeVisible()
  await theirs.context().close()
})

test('a shared order outlives the plan, until sharing is stopped', async ({ page, browser, baseURL }) => {
  const link = await share(page)
  expect(await share(page), 'the same order has the same link').toBe(link)
  await order(page, 'Computersalg').getByRole('button', { name: /purchased/i }).click()
  await expect(order(page, 'Computersalg')).toBeHidden()

  const theirs = await stranger(browser, baseURL)
  await theirs.goto(link)
  await expect(row(theirs, /SanDisk/)).toBeVisible()

  await page.getByRole('button', { name: /stop sharing/i }).click()
  await expect(page.getByRole('heading', { name: /shared orders/i })).toBeHidden()
  await theirs.reload()
  await expect(screen(theirs, /link/i)).toBeVisible()
  await expect(row(theirs, /SanDisk/)).toBeHidden()
  await theirs.context().close()
})

test('copies the link', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const link = await share(page)
  await page.getByRole('button', { name: /copy link/i }).click()
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(link)
})

test('shares nothing when the plan on screen is an old one', async ({ page, api }) => {
  await page.goto('/plan')
  const button = order(page, 'Computersalg').getByRole('button', { name: 'Share', exact: true })
  await expect(button).toBeVisible()
  const card = (await api.items()).find(({ name }) => name.includes('SanDisk'))
  await api.change(card?.id ?? 0, { quantity: 3 })
  await button.click()
  await expect(page.getByRole('alert')).toContainText(/plan has changed/i)
  await expect(page.getByRole('dialog')).toBeHidden()
})
