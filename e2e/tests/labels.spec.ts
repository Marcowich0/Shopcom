import type { Page } from '@playwright/test'
import { choose, expect, kr, links, order, project, row, screen, test } from './shopcom.ts'

test.beforeEach(({ api }) => api.signIn())

const group = (page: Page, name: string) => page.getByRole('region', { name, exact: true })
const goTo = (page: Page, name: RegExp) => page.getByRole('navigation').getByRole('link', { name }).click()

test('gives an item a new project and a buyer, from its row', async ({ page, api }) => {
  await api.add(links.card)
  await page.goto('/')
  const card = row(page, /SanDisk/)
  await card.getByRole('button', { name: /change the project/i }).click()

  const form = page.getByRole('dialog')
  await form.getByRole('radio', { name: 'Company' }).check()
  await form.getByLabel(/new project/i).fill('Home server')
  await form.getByRole('button', { name: /save/i }).click()
  await expect(form).toBeHidden()
  await expect(row(project(page, 'Home server'), /SanDisk/)).toContainText('Company')

  await page.reload()
  await expect(row(project(page, 'Home server'), /SanDisk/)).toBeVisible()
  await choose(card, /project/i)
  await expect(form.getByRole('radio', { name: 'Home server' })).toBeChecked()
  await expect(form.getByRole('radio', { name: 'Company' })).toBeChecked()
})

// Together at Computersalg they cost 431 kr. with free shipping. Apart, the card costs
// 292 + 49 there, and the plug 129 + 39 at Power.
test('never puts personal and company items in one order', async ({ page, api }) => {
  const { id } = await api.add(links.card)
  await api.add(links.plug)
  await api.change(id, { buyer: 'company' })
  await page.goto('/plan')

  await expect(page.getByRole('article')).toHaveCount(2)
  await expect(kr(order(page, 'Power', group(page, 'Personal')), '168,00')).toBeVisible()
  const company = order(page, 'Computersalg', group(page, 'Company'))
  await expect(kr(company, '341,00')).toBeVisible()

  await company.getByRole('button', { name: /purchased/i }).click()
  await expect(group(page, 'Company')).toBeHidden()
  await expect(order(page, 'Power')).toBeVisible()
  await goTo(page, /history/i)
  await expect(order(page, 'Computersalg')).toContainText('Company')
})

test('adds the same product again for the other buyer', async ({ page, api }) => {
  await api.add(links.card)
  await page.goto('/')
  await page.getByLabel(/product link/i).fill(links.card)
  await page.getByRole('button', { name: 'Add', exact: true }).click()
  await page.getByRole('button', { name: /add again/i }).click()

  const form = page.getByRole('dialog')
  await form.getByRole('radio', { name: 'Company' }).check()
  await form.getByRole('button', { name: /save/i }).click()
  await expect(form).toBeHidden()
  await expect(row(page, /SanDisk/)).toHaveCount(2)
  await expect(row(page, /SanDisk/).filter({ hasText: 'Company' })).toHaveCount(1)

  await goTo(page, /plan/i)
  for (const buyer of ['Personal', 'Company']) {
    await expect(kr(order(page, 'Computersalg', group(page, buyer)), '341,00')).toBeVisible()
  }
})

test('shows only one project or buyer', async ({ page, api }) => {
  const projectId = await api.addProject('Home server')
  await api.change((await api.add(links.card)).id, { projectId })
  await api.change((await api.add(links.plug)).id, { buyer: 'company' })
  await page.goto('/')
  await expect(row(page, /Tapo/)).toBeVisible()

  const projects = page.getByRole('combobox', { name: /project/i })
  await projects.selectOption('Home server')
  await expect(row(page, /Tapo/)).toBeHidden()
  await expect(row(page, /SanDisk/)).toBeVisible()
  await projects.selectOption('')
  await page.getByRole('combobox', { name: /buyer/i }).selectOption('Company')
  await expect(row(page, /SanDisk/)).toBeHidden()
  await expect(row(page, /Tapo/)).toBeVisible()
})

test('adds up what a project costs, also after a correction', async ({ page, api }) => {
  const projectId = await api.addProject('Home server')
  await api.addProject('Garden')
  await api.change((await api.add(links.card)).id, { projectId, buyer: 'company' })
  await api.change((await api.add(links.plug)).id, { projectId })
  await page.goto('/plan')
  await group(page, 'Company').getByRole('button', { name: /purchased/i }).click()
  await expect(group(page, 'Company')).toBeHidden()

  await goTo(page, /projects/i)
  await expect(screen(page, /projects/i)).toBeVisible()
  const server = row(page, /Home server/)
  // The card, without its shipping of 49 kr., and the plug that is still on the list.
  await expect(kr(server, '292,00')).toBeVisible()
  await expect(kr(server, '129,00')).toBeVisible()
  await expect(kr(page.getByRole('region', { name: /everything/i }), '49,00')).toBeVisible()

  await server.getByRole('link', { name: /bought/i }).click()
  await expect(screen(page, /history/i)).toBeVisible()
  await row(page, /SanDisk/).getByRole('button', { name: /change the project/i }).click()
  const form = page.getByRole('dialog')
  await form.getByRole('radio', { name: 'Garden' }).check()
  await form.getByRole('button', { name: /save/i }).click()
  await expect(form).toBeHidden()

  await goTo(page, /projects/i)
  await expect(kr(row(page, /Garden/), '292,00')).toBeVisible()
  await expect(kr(server, '292,00')).toBeHidden()
})

test('keeps the items of a project that is deleted', async ({ page, api }) => {
  const projectId = await api.addProject('Home server')
  await api.change((await api.add(links.card)).id, { projectId })
  await page.goto('/projects')
  await page.getByRole('button', { name: /delete home server/i }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Delete', exact: true }).click()
  await expect(row(page, /Home server/)).toBeHidden()

  await goTo(page, /^list/i)
  await expect(row(page, /SanDisk/).getByRole('button', { name: /add project/i })).toBeVisible()
})

test('groups the list by project, with what each costs', async ({ page, api }) => {
  const projectId = await api.addProject('Home server')
  await api.change((await api.add(links.card)).id, { projectId, quantity: 2 })
  await api.change((await api.add(links.cable)).id, { projectId })
  await api.add(links.plug)
  await api.add(links.camera)
  await page.goto('/')

  await expect(project(page, 'Home server').getByRole('listitem')).toHaveCount(2)
  await expect(project(page, 'No project').getByRole('listitem')).toHaveCount(2)
  const heading = (name: RegExp) => page.getByRole('main').locator('header').filter({ has: page.getByRole('heading', { name }) })
  // 2 × 292 + 119, and 129 without the camera, which has no price.
  await expect(kr(heading(/^Home server/), '703,00')).toBeVisible()
  await expect(kr(heading(/^No project/), '129,00')).toBeVisible()
  await expect(heading(/^No project/)).toContainText(/1 without a price/i)
  await expect(kr(heading(/^Buy now/), '832,00')).toBeVisible()

  await choose(row(page, /SanDisk/), /later/i)
  await expect(kr(heading(/^Buy now/), '248,00')).toBeVisible()
  await expect(project(page, 'Home server')).toHaveCount(2)
})
