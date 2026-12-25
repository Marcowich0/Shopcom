import assert from 'node:assert/strict'
import { test } from 'node:test'
import { matchesSearch, readVariants, shortTitle } from './variants.ts'

const variant = (name: string) => ({ id: name, name, imageUrl: null, priceDkk: null, stock: 'in_stock' as const })

test('choices in the names become filters', () => {
  const { named, facets } = readVariants(
    ['White / Refill / 1kg', 'White / With spool / 1kg', 'Red / Refill / 1kg', 'Blue / Refill / 1kg'].map(variant),
  )
  assert.deepEqual(facets, [{ index: 1, values: ['Refill', 'With spool'] }])
  assert.equal(named[1]?.title, 'White, With spool')
  assert.equal(shortTitle(named[1]!, facets, { 1: 'With spool' }), 'White')
  assert.equal(shortTitle(named[1]!, facets, {}), 'White, With spool')
})

test('names of different shapes are left alone', () => {
  const { named, facets } = readVariants(['White / Refill', 'Red'].map(variant))
  assert.deepEqual(facets, [])
  assert.equal(named[0]?.title, 'White / Refill')
})

test('one choice needs no filter', () => {
  assert.deepEqual(readVariants(['White / 1kg', 'Red / 1kg'].map(variant)).facets, [])
})

test('search takes words in any order', () => {
  assert.ok(matchesSearch('Jade White (10100) / Refill', 'refill jade'))
  assert.ok(matchesSearch('Jade White', ' '))
  assert.ok(!matchesSearch('Jade White', 'red'))
})
