import assert from 'node:assert/strict'
import { test } from 'node:test'
import { byName, byProject, filterQuery, inProject, noFilter, ofBuyer, readFilter, subtotal } from './labels.ts'

test('a filter survives being in the address', () => {
  for (const filter of [
    noFilter,
    { project: 3, buyer: null },
    { project: 'none', buyer: 'company' },
    { project: null, buyer: 'personal' },
  ] as const) {
    assert.deepEqual(readFilter(new URLSearchParams(filterQuery(filter))), filter)
  }
  assert.equal(filterQuery(noFilter), '')
})

test('what makes no sense in the address filters nothing', () => {
  assert.deepEqual(readFilter(new URLSearchParams('project=x&buyer=me')), noFilter)
  assert.deepEqual(readFilter(new URLSearchParams('project=0&buyer=')), noFilter)
})

test('filters by project and buyer', () => {
  const shed = { id: 3, name: 'Shed' }
  assert.ok(inProject(shed, noFilter) && inProject(null, noFilter))
  assert.ok(inProject(shed, { project: 3, buyer: null }))
  assert.ok(!inProject(null, { project: 3, buyer: null }))
  assert.ok(inProject(null, { project: 'none', buyer: null }))
  assert.ok(!inProject(shed, { project: 'none', buyer: null }))
  assert.ok(ofBuyer('company', { project: null, buyer: 'company' }))
  assert.ok(!ofBuyer('personal', { project: null, buyer: 'company' }))
})

test('sorts projects the Danish way', () => {
  const names = ['Åen', 'Ærø', 'bil', 'Øl', 'Printer 10', 'Printer 9']
  assert.deepEqual(
    names.map((name, id) => ({ id, name })).toSorted(byName).map(({ name }) => name),
    ['bil', 'Printer 9', 'Printer 10', 'Ærø', 'Øl', 'Åen'],
  )
})

test('groups by project, with what has none last', () => {
  const shed = { id: 1, name: 'Shed' }
  const attic = { id: 2, name: 'Attic' }
  const items = [
    { n: 1, project: null },
    { n: 2, project: shed },
    { n: 3, project: attic },
    { n: 4, project: { ...shed } },
  ]
  assert.deepEqual(
    byProject(items).map((group) => [group.project?.name, group.items.map(({ n }) => n)]),
    [
      ['Attic', [3]],
      ['Shed', [2, 4]],
      [undefined, [1]],
    ],
  )
  assert.deepEqual(byProject([]), [])
})

test('adds up quantities, and counts what has no price', () => {
  const best = { offerId: 1, shopId: 'a', shopName: 'A', priceDkk: 1250, stock: 'in_stock', estimate: false, manual: false } as const
  assert.deepEqual(subtotal([{ best, quantity: 3 }, { best: null, quantity: 2 }, { best, quantity: 1 }]), { dkk: 5000, unpriced: 1 })
  assert.deepEqual(subtotal([]), { dkk: 0, unpriced: 0 })
})
