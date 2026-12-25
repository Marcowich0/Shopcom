import { expect, kr, links, password, row, screen, test } from './shopcom.ts'

test('adds what a phone shares, also when it has to sign in first', async ({ page, api, server }) => {
  const manifest = (await (await page.request.get('/manifest.webmanifest')).json()) as {
    share_target: { action: string; method: string; params: Record<string, string> }
  }
  const { action, method, params } = manifest.share_target
  expect(method).toBe('GET')
  // Android puts the link inside the text more often than in the field for it.
  const address = new URL(action, server.url)
  address.searchParams.set(params['title'] ?? '', 'Tapo P110')
  address.searchParams.set(params['text'] ?? '', `Look at this: ${links.plug}`)

  await page.goto(address.href)
  await page.getByLabel('Password', { exact: true }).fill(password)
  await page.getByRole('button', { name: /sign in/i }).click()

  // Any website could have led here, so nothing is added without asking.
  const add = page.getByRole('button', { name: /^add/i })
  await expect(add).toBeVisible()
  await expect(page.getByRole('main')).toContainText('power.dk')
  expect(await api.items()).toHaveLength(0)

  await add.click()
  await expect(screen(page, /^list/i)).toBeVisible()
  await expect(kr(row(page, /Tapo P110/), '129,00')).toBeVisible()
})
