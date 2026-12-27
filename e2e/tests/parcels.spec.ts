import { expect, links, row, screen, test } from './shopcom.ts'

const sent = {
  subject: 'Your parcel is on its way',
  text: [
    'Shop: Computersalg',
    'Order number: 4410882',
    'Carrier: GLS',
    'Tracking number: 90211 4458',
    'Place: Taulov',
    'News: GLS has the parcel.',
    'Follow it at https://gls.example/track/902114458',
  ].join('\n'),
}
const ready = {
  subject: 'Your parcel is ready',
  text: 'Tracking number: 902114458\nPick up at: Super Kiosk\nCode: 7788\nNews: The parcel waits for you.',
}

test('a parcel is followed from mails, together with what was bought', async ({ page, api }) => {
  await api.signIn()
  await api.add(links.card)
  await page.goto('/plan')
  await page.getByRole('button', { name: /purchased/i }).click()
  await expect(page.getByRole('button', { name: 'Undo', exact: true })).toBeVisible()
  await api.saveClaudeKey()
  await api.mail({ subject: 'We confirm your order', text: 'Shop: Computersalg\nOrder number: 4410882\nNews: Thanks.' }, sent)

  await page.goto('/')
  await page.getByRole('navigation').getByRole('link', { name: /parcels/i }).click()
  await expect(screen(page, /parcels/i)).toBeVisible()
  const parcel = page.getByRole('article').filter({ hasText: 'Computersalg' })
  await expect(parcel).toHaveCount(1)
  await expect(parcel).toContainText('Taulov')
  await expect(row(parcel, /SanDisk/)).toBeVisible()
  await expect(parcel.getByRole('link', { name: /gls\.example/ })).toHaveAttribute('href', 'https://gls.example/track/902114458')

  await api.mail(ready)
  await page.reload()
  await expect(parcel).toContainText('Super Kiosk')
  await expect(parcel).toContainText('7788')
  await parcel.getByText('Details').click()
  await expect(parcel.getByRole('button', { name: /mail/i })).toHaveCount(3)

  await parcel.getByRole('button', { name: /delivered/i }).click()
  await expect(page.getByRole('article')).toHaveCount(0)
  await expect(row(page, /SanDisk/)).toBeVisible()
  await page.getByRole('button', { name: 'Undo', exact: true }).click()
  await expect(parcel).toContainText('7788')
  await parcel.getByRole('button', { name: /remove/i }).click()
  await expect(page.getByRole('article')).toHaveCount(0)
  await page.reload()
  await expect(row(page, /on its way/)).toBeVisible()
  await expect(page.getByRole('article')).toHaveCount(0)
})

test('a mail can be read before there is a key, and is understood once there is', async ({ page, api }) => {
  await api.signIn()
  await api.mail(sent)
  await page.goto('/parcels')
  await row(page, /on its way/).getByRole('button', { name: /open/i }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Order number: 4410882')
  await expect(dialog.getByRole('link', { name: /gls\.example/ })).toHaveAttribute('href', 'https://gls.example/track/902114458')
  await page.keyboard.press('Escape')
  await expect(page.getByRole('article')).toHaveCount(0)

  await page.getByRole('main').getByRole('link', { name: /settings/i }).click()
  await page.getByLabel(/claude.*key/i).fill('any-key-will-do')
  await page.getByRole('button', { name: /save.*claude/i }).click()
  await expect(page.getByRole('button', { name: /remove.*claude/i })).toBeVisible()
  await page.goto('/parcels')
  await expect(page.getByRole('article')).toContainText('Computersalg')
})

test('an agent can use the list until its token is removed', async ({ page, api, request }) => {
  await api.signIn()
  await page.goto('/settings')
  await page.getByRole('button', { name: /make.*agent token/i }).click()
  const command = page.getByText(/^claude mcp add/)
  await expect(command).toBeVisible()
  const said = (await command.textContent()) ?? ''
  const token = /shopcom_\w+/.exec(said)?.[0] ?? ''
  const address = /http\S+\/mcp/.exec(said)?.[0] ?? ''
  const call = () =>
    request.post(address, {
      headers: { Authorization: `Bearer ${token}`, Accept: 'application/json, text/event-stream' },
      data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'add_item', arguments: { name: 'Desk lamp' } } },
    })
  const response = await call()
  expect(await response.text()).toContain('Desk lamp')

  await page.reload()
  await expect(page.getByRole('button', { name: /replace.*agent token/i })).toBeVisible()
  await expect(page.getByText(token)).toHaveCount(0)
  await page.getByRole('button', { name: /remove.*agent token/i }).click()
  await expect(page.getByRole('button', { name: /make.*agent token/i })).toBeVisible()
  expect((await call()).status()).toBe(401)
  await page.goto('/')
  await expect(row(page, /Desk lamp/)).toBeVisible()
})
