import assert from 'node:assert/strict'
import { test } from 'node:test'
import { findLink, hostOf, productNameFrom, shopNameFrom } from './link.ts'

test('finds the link wherever the phone put it', () => {
  const link = 'https://www.proshop.dk/Hukommelseskort/x/2773177'
  assert.equal(findLink(link), link)
  assert.equal(findLink(null, `SanDisk 128 GB ${link}`, 'SanDisk'), link)
  assert.equal(findLink('', `Look (${link}).`), link)
  assert.equal(findLink('www.power.dk/p-4302396/'), 'https://www.power.dk/p-4302396/')
  assert.equal(findLink('  HTTPS://proshop.dk/a '), 'https://proshop.dk/a')
})

test('keeps parentheses that belong to the link', () => {
  assert.equal(findLink('https://shop.dk/a_(b)'), 'https://shop.dk/a_(b)')
})

test('refuses what is not a web link', () => {
  for (const text of [
    '',
    'SanDisk 128 GB',
    'javascript:alert(1)',
    'file:///etc/passwd',
    'http://localhost/x',
    undefined,
  ]) {
    assert.equal(findLink(text), null, String(text))
  }
})

test('guesses names from the address', () => {
  assert.equal(hostOf('https://www.elgiganten.dk/product/1'), 'elgiganten.dk')
  assert.equal(shopNameFrom('https://www.elgiganten.dk/product/1'), 'Elgiganten')
  assert.equal(
    productNameFrom('https://www.elgiganten.dk/product/lyd/sony-wh-1000xm5-traadloese-hovedtelefoner/508340'),
    'Sony wh 1000xm5 traadloese hovedtelefoner',
  )
  assert.equal(productNameFrom('https://www.power.dk/p-4302396/'), '')
})
