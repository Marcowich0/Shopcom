import { choose, expect, links, row, screen, test } from './shopcom.ts'

test.beforeEach(({ api }) => api.signIn())

test('says which variant was chosen, wherever the item is named', async ({ page, api }) => {
  const { id } = await api.add(links.filament)
  await page.goto('/')
  await row(page, /PLA Basic/).getByRole('link', { name: /choose a variant/i }).click()
  const variants = page.getByRole('dialog')
  await variants.getByRole('button', { name: /black/i }).first().click()
  await expect(variants).toBeHidden()

  const chosen = /Black \(\d+\)/
  await expect(page).toHaveURL(new RegExp(`/items/${id}`))
  await expect(page.getByRole('main').getByText(chosen)).toBeVisible()
  await expect(page.locator('#prices')).toContainText(/listed \u20ac\d/i)

  await page.goto('/')
  await expect(row(page, /PLA Basic/)).toContainText(chosen)
  await page.goto('/plan')
  await expect(row(page, /PLA Basic/)).toContainText(chosen)
  await page.getByRole('button', { name: /purchased/i }).click()
  await expect(page.getByText(/moved to history/i)).toBeVisible()
  await page.goto('/history')
  await expect(row(page, /PLA Basic/)).toContainText(chosen)
})

test('goes back to the same place in a long list, and finds things in it', async ({ page, api }) => {
  for (let number = 1; number <= 24; number++) await api.addByHand(`Spare part ${number}`)
  await page.goto('/')
  await row(page, /Spare part 3(?!\d)/).getByRole('link', { name: /spare part/i }).click()
  await expect(screen(page, /Spare part 3/)).toBeVisible()
  await page.getByRole('main').getByRole('link', { name: 'List' }).click()
  await expect(screen(page, /list/i)).toBeVisible()
  await expect(row(page, /Spare part 3(?!\d)/)).toBeInViewport()

  const find = page.getByRole('searchbox', { name: /find in the list/i })
  await find.fill('part 17')
  await expect(page.getByRole('listitem').filter({ hasText: 'Spare part' })).toHaveCount(1)
  await expect(row(page, /Spare part 17/)).toBeVisible()
  await find.fill('nothing like this')
  await page.getByRole('button', { name: /show all/i }).click()
  await expect(page.getByRole('listitem').filter({ hasText: 'Spare part' })).toHaveCount(24)
})

test('goes on with the next row after one is moved', async ({ page, api }) => {
  await api.add(links.card)
  await api.add(links.plug)
  await page.goto('/')
  const moves = page.getByRole('button', { name: /^move to later/i })
  const first = (await moves.nth(0).getAttribute('aria-label')) ?? ''
  const second = (await moves.nth(1).getAttribute('aria-label')) ?? ''
  await page.getByRole('button', { name: first }).press('Enter')
  await expect(page.getByRole('button', { name: second })).toBeFocused()
  await expect(page.getByText(/^moved .* to later/i)).toBeVisible()
})

test('does everything with an item from its row', async ({ page, api }) => {
  await api.add(links.card)
  await api.add(links.plug)
  await page.goto('/')
  const card = row(page, /SanDisk/)
  const dialog = page.getByRole('dialog')

  await test.step('the menu works with the keyboard', async () => {
    const more = card.getByRole('button', { name: /^more/i })
    await more.press('Enter')
    await expect(card.getByRole('menuitem').first()).toBeFocused()
    await page.keyboard.press('ArrowUp')
    await expect(card.getByRole('menuitem').last()).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(card.getByRole('menu')).toBeHidden()
    await expect(more).toBeFocused()
  })

  await test.step('its button closes it again', async () => {
    const more = card.getByRole('button', { name: /^more/i })
    await more.click()
    await expect(card.getByRole('menu')).toBeVisible()
    await more.click()
    await expect(card.getByRole('menu')).toBeHidden()
  })

  await test.step('edit', async () => {
    await choose(card, /edit/i)
    await dialog.getByLabel('Product', { exact: true }).fill('Card for the camera')
    await dialog.getByRole('button', { name: /save/i }).click()
    await expect(dialog).toBeHidden()
    await expect(row(page, /Card for the camera/)).toBeVisible()
  })

  await test.step('add again', async () => {
    await choose(row(page, /Tapo/), /add again/i)
    await dialog.getByRole('button', { name: /cancel/i }).click()
    await expect(row(page, /Tapo/)).toHaveCount(2)
  })

  await test.step('delete', async () => {
    const renamed = row(page, /Card for the camera/)
    await choose(renamed, /delete/i)
    await dialog.getByRole('button', { name: /cancel/i }).click()
    await expect(renamed).toBeVisible()
    await choose(renamed, /delete/i)
    await dialog.getByRole('button', { name: 'Delete', exact: true }).click()
    await expect(renamed).toBeHidden()
    await expect(screen(page, /list/i)).toBeVisible()
    await expect.poll(async () => (await api.items()).length).toBe(2)
  })
})
