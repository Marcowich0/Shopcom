import { AxeBuilder } from '@axe-core/playwright'
import type { Page } from '@playwright/test'
import { choose, expect, links, quantityOf, row, screen, test } from './shopcom.ts'

const aParcel = {
  subject: 'Your parcel is on its way',
  text: `Shop: A shop with quite a long name\nTracking number: ${'1234567890'.repeat(4)}\nNews: It left.\nSee https://tracking.a-carrier-with-a-long-name.example/${'x'.repeat(300)}`,
}

/** Whether the page is painted dark, whatever the way it is done. */
const isDark = (page: Page) =>
  page.evaluate(() => {
    const canvas = document.createElement('canvas').getContext('2d')
    if (!canvas) throw new Error('no canvas')
    for (const element of [document.documentElement, document.body]) {
      canvas.fillStyle = getComputedStyle(element).backgroundColor
      canvas.fillRect(0, 0, 1, 1)
    }
    const [red = 0, green = 0, blue = 0] = canvas.getImageData(0, 0, 1, 1).data
    return red + green + blue < 3 * 100
  })

test('is dark when the device is, unless told otherwise', async ({ page, api }) => {
  await api.signIn()
  await page.emulateMedia({ colorScheme: 'light' })
  await page.goto('/settings')
  await expect.poll(() => isDark(page)).toBe(false)
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect.poll(() => isDark(page)).toBe(true)

  await page.getByRole('radio', { name: 'Light' }).check()
  await expect.poll(() => isDark(page)).toBe(false)
  await page.reload()
  await expect(screen(page, /settings/i)).toBeVisible()
  expect(await isDark(page)).toBe(false)
})

for (const colorScheme of ['light', 'dark'] as const) {
  test(`every screen is accessible and fits, ${colorScheme}`, async ({ page, api }) => {
    test.setTimeout(120_000)
    await page.emulateMedia({ colorScheme })

    /** Looks at what is on screen now. `soft`, so one run reports every screen. */
    const look = (name: string) =>
      test.step(name, async () => {
        await expect(page.locator('[aria-busy="true"]')).toHaveCount(0)
        expect(await isDark(page), `${name} is ${colorScheme}`).toBe(colorScheme === 'dark')
        const { violations } = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice'])
          .analyze()
        const found = violations.flatMap(({ id, help, nodes }) =>
          nodes.map(({ target, failureSummary }) => `${id}: ${help}\n  ${target.join(' ')}\n  ${failureSummary}`),
        )
        expect.soft(found, `accessibility of ${name}`).toEqual([])
        const wider = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
        expect.soft(wider, `pixels that ${name} is wider than the window`).toBeLessThanOrEqual(0)
      })
    const dialog = page.getByRole('dialog')
    const close = async () => {
      await page.keyboard.press('Escape')
      await expect(dialog).toBeHidden()
    }

    await page.goto('/')
    await page.getByRole('button', { name: /sign in/i }).click()
    await expect(page.getByLabel('Password', { exact: true })).toHaveAttribute('aria-invalid', 'true')
    await look('the login with an error')

    await api.signIn()
    await page.goto('/')
    await expect(page.getByLabel(/product link/i)).toBeVisible()
    await look('the empty list')
    await page.goto('/plan')
    await expect(page.getByRole('main').getByRole('link')).not.toHaveCount(0)
    await look('the empty plan')
    await page.goto('/history')
    await expect(page.getByRole('main').getByRole('link')).not.toHaveCount(0)
    await look('the empty history')
    await page.goto('/projects')
    await expect(screen(page, /projects/i)).toBeVisible()
    await look('the projects before there are any')
    await page.goto('/parcels')
    await expect(page.getByRole('main').getByRole('link')).not.toHaveCount(0)
    await look('the parcels before there are any')

    await api.add(links.mouse)
    await page.goto('/plan')
    await page.getByRole('button', { name: /purchased/i }).click()
    await expect(page.getByRole('button', { name: 'Undo', exact: true })).toBeVisible()
    await look('the message after a purchase')
    const items: Record<string, number> = {}
    for (const name of ['card', 'cable', 'soldOut', 'filament', 'camera'] as const) {
      items[name] = (await api.add(links[name])).id
    }
    await api.add(links.plug, { priority: 'later' })
    const projectId = await api.addProject('Home server')
    await api.change(items['card'] ?? 0, { projectId, buyer: 'company' })
    await api.change(items['filament'] ?? 0, { projectId })

    await page.goto('/')
    await expect(row(page, /SanDisk/)).toBeVisible()
    await page.getByLabel(/product link/i).fill(links.blocked)
    await page.getByRole('button', { name: 'Add', exact: true }).click()
    const byHand = page.locator('li').filter({ hasText: 'elgiganten.dk' }).getByRole('button', { name: /by hand/i })
    await expect(byHand).toBeVisible()
    await quantityOf(row(page, /SanDisk/))
    await look('the list with a link that failed')
    await byHand.click()
    await dialog.getByLabel('Product', { exact: true }).fill('')
    await dialog.getByRole('button', { name: /^add/i }).click()
    await expect(dialog.getByLabel('Product', { exact: true })).toHaveAttribute('aria-invalid', 'true')
    await look('the form for adding by hand, with errors')
    await close()

    await row(page, /SanDisk/).getByRole('button', { name: /^more/i }).click()
    await expect(page.getByRole('menu')).toBeVisible()
    await look('the menu of an item')
    await page.keyboard.press('Escape')
    await choose(row(page, /SanDisk/), /project/i)
    await expect(dialog).toBeVisible()
    await look('the form for project and buyer')
    await close()

    await page.goto('/plan')
    await expect(page.getByRole('region', { name: 'Company', exact: true })).toBeVisible()
    await look('the plan')
    await page.getByRole('button', { name: 'Share', exact: true }).first().click()
    await expect(dialog).toBeVisible()
    await look('the link to a shared order')
    const link = await dialog.getByLabel('Link', { exact: true }).inputValue()
    await close()
    await expect(page.getByRole('heading', { name: /shared orders/i })).toBeVisible()
    await look('the plan with a shared order')
    await page.goto(link)
    await expect(page.getByRole('listitem').first()).toBeVisible()
    await look('a shared order')
    await page.goto('/o/no-such-order')
    await expect(screen(page, /link/i)).toBeVisible()
    await look('a shared order that is gone')
    await page.goto('/projects')
    await expect(row(page, /Home server/)).toBeVisible()
    await look('the projects')
    await page.getByRole('button', { name: /rename/i }).click()
    await dialog.getByLabel('Name', { exact: true }).fill('')
    await dialog.getByRole('button', { name: /save/i }).click()
    await expect(dialog.getByLabel('Name', { exact: true })).toHaveAttribute('aria-invalid', 'true')
    await look('the form for a project, with an error')
    await close()
    await page.goto('/history')
    await expect(page.getByRole('article')).toHaveCount(1)
    await look('the history')

    await api.mail(aParcel)
    await page.goto('/parcels')
    await expect(row(page, /on its way/)).toBeVisible()
    await look('a mail that waits for a key')
    await api.saveClaudeKey()
    await page.goto('/parcels')
    await expect(page.getByRole('article')).toHaveCount(1)
    await page.getByText('Details').click()
    await look('the parcels')
    await row(page, /on its way/).getByRole('button', { name: /open/i }).click()
    await expect(dialog.getByRole('link')).toBeVisible()
    await look('a mail')
    await close()

    await page.goto(`/items/${items['card']}`)
    await expect(page.locator('#prices').getByRole('listitem')).toHaveCount(3)
    await look('an item')
    await page.locator('#prices').getByRole('button', { name: /edit/i }).first().click()
    await expect(dialog).toBeVisible()
    await look('the form for a price')
    await close()
    await page.getByRole('button', { name: /delete/i }).click()
    await expect(dialog).toBeVisible()
    await look('the question before deleting')
    await close()
    await page.goto(`/items/${items['cable']}`)
    await expect(page.getByRole('button', { name: /^same product/i })).toBeVisible()
    await look('an item with a match to check')
    await page.goto(`/items/${items['soldOut']}`)
    await expect(page.locator('#prices').getByRole('listitem')).toHaveCount(2)
    await look('an item that is sold out')
    await page.goto(`/items/${items['camera']}`)
    await expect(page.getByRole('button', { name: /enter price/i })).toBeVisible()
    await look('an item without a price')
    await page.goto(`/items/${items['filament']}`)
    await expect(page.getByRole('button', { name: /variant/i })).toBeVisible()
    await look('an item without a variant')
    await page.getByRole('button', { name: /variant/i }).click()
    await expect(dialog.getByRole('listitem')).toHaveCount(6)
    await look('the variants')
    await close()

    await page.goto('/settings')
    await expect(row(page, /Computersalg/)).toBeVisible()
    await page.getByRole('button', { name: /make.*agent token/i }).click()
    await expect(page.getByText(/^claude mcp add/)).toBeVisible()
    await look('the settings')
    await page.getByRole('button', { name: /edit.*computersalg/i }).click()
    await expect(dialog).toBeVisible()
    await look('the form for a shipping rule')
    await close()

    await page.goto(`/share?text=${encodeURIComponent(links.mouse)}`)
    await expect(page.getByRole('main')).toContainText('proshop.dk')
    await look('a shared link')
    await page.goto('/share?text=nothing')
    await expect(page.getByLabel(/product link/i)).toBeVisible()
    await look('a share without a link')
    await page.goto('/items/9999')
    await expect(page.getByRole('main').getByRole('link')).not.toHaveCount(0)
    await look('an item that does not exist')
    await page.goto('/no-such-page')
    await expect(page.getByRole('main').getByRole('link')).not.toHaveCount(0)
    await look('an address that does not exist')
  })
}

for (const { name, width, text } of [
  { name: 'a narrow window', width: 320, text: '100%' },
  { name: 'text at twice the size', width: 390, text: '200%' },
]) {
  test(`every screen fits ${name}`, async ({ page, api }) => {
    await api.signIn()
    const { id } = await api.add(links.card)
    await api.add(links.cable)
    await api.add(links.soldOut)
    const projectId = await api.addProject('Workshop and greenhouse automation')
    await api.change(id, { projectId, buyer: 'company' })
    await api.saveClaudeKey()
    await api.mail(aParcel)
    await page.setViewportSize({ width, height: 700 })
    const main = page.getByRole('main')
    await page.goto('/plan')
    await page.getByRole('button', { name: 'Share', exact: true }).first().click()
    const link = await page.getByRole('dialog').getByLabel('Link', { exact: true }).inputValue()
    for (const [path, loaded] of [
      [new URL(link).pathname, page.getByRole('listitem').first()],
      ['/', row(page, /SanDisk/)],
      ['/plan', page.getByRole('article').first()],
      [`/items/${id}`, page.locator('#prices').getByRole('listitem').first()],
      ['/projects', row(page, /greenhouse/)],
      ['/parcels', page.getByRole('article').first()],
      ['/history', main.getByRole('link').first()],
      ['/settings', row(page, /Computersalg/)],
    ] as const) {
      await page.goto(path)
      await expect(loaded).toBeVisible()
      await expect(page.locator('[aria-busy="true"]')).toHaveCount(0)
      await page.evaluate((size) => (document.documentElement.style.fontSize = size), text)
      const wider = () => page.evaluate((w) => document.documentElement.scrollWidth - w, width)
      await expect.soft.poll(wider, { message: `pixels that ${path} is too wide` }).toBeLessThanOrEqual(0)
    }
  })
}
