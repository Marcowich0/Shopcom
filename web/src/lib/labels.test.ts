import assert from 'node:assert/strict'
import { test } from 'node:test'
import { byName, filterQuery, inProject, noFilter, ofBuyer, readFilter } from './labels.ts'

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
