import { type Page } from '@playwright/test'
import { expect, kr, links, row, screen, test } from './shopcom.ts'

/** Sees the screens once, and waits until the service worker has the app and what was seen is saved. */
async function seeEverything(page: Page, item: string) {
  await page.goto(item)
  await expect(kr(page.locator('#prices'), '292,00')).toBeVisible()
  await page.goto('/plan')
  await expect(kr(page.getByRole('article'), '341,00')).toBeVisible()
  await page.goto('/')
  await expect(row(page, /SanDisk/)).toBeVisible()
  await page.waitForFunction(() => navigator.serviceWorker.controller?.state === 'activated')
}

async function readEverything(page: Page, item: string) {
  await expect(kr(row(page, /SanDisk/), '292,00')).toBeVisible()
  await page.getByRole('navigation').getByRole('link', { name: /plan/i }).click()
  await expect(kr(page.getByRole('article'), '341,00')).toBeVisible()
  await page.goto(item)
  await expect(screen(page, /SanDisk/)).toBeVisible()
  await expect(kr(page.locator('#prices'), '351,00')).toBeVisible()
}

test.beforeEach(({ api }) => api.signIn())

test('can be opened and read without a network, and changed again after', async ({ page, api, context }) => {
  const item = `/items/${(await api.add(links.card)).id}`
  await seeEverything(page, item)

  await context.setOffline(true)
  await page.reload()
  await expect(page.getByText(/offline/i).first()).toBeVisible()
  await readEverything(page, item)
  await page.goto('/')
  const later = row(page, /SanDisk/).getByRole('button', { name: /later/i })
  await expect(later).toHaveAttribute('aria-disabled', 'true')

  await context.setOffline(false)
  await expect(later).not.toHaveAttribute('aria-disabled')
  await later.click()
  await expect.poll(async () => (await api.items())[0]).toMatchObject({ priority: 'later' })
})

test('can be read when the server is off', async ({ page, api, server }) => {
  const item = `/items/${(await api.add(links.card)).id}`
  await seeEverything(page, item)
  await server.stop()
  await page.reload()
  await readEverything(page, item)
})
