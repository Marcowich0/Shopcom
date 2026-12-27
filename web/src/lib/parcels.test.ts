import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { Parcel } from '../api/types.ts'
import { byUrgency, expectedText, formatDayText, mailPieces } from './parcels.ts'

const parcel = (change: Partial<Parcel>): Parcel => ({
  id: 1,
  shop: null,
  contents: null,
  orderNumber: null,
  carrier: null,
  trackingNumber: null,
  trackingUrl: null,
  status: 'shipped',
  statusAt: '2026-12-20T10:00:00Z',
  place: null,
  expectedFrom: null,
  expectedTo: null,
  pickupPlace: null,
  pickupCode: null,
  pickupBy: null,
  purchase: null,
  events: [],
  ...change,
})

test('what needs Marc comes first, then what arrives first', () => {
  const sorted = byUrgency([
    parcel({ id: 1, status: 'delivered', statusAt: '2026-12-21T10:00:00Z' }),
    parcel({ id: 2, status: 'delivered', statusAt: '2026-12-22T10:00:00Z', expectedFrom: '2026-12-30' }),
    parcel({ id: 3 }),
    parcel({ id: 4, expectedFrom: '2026-12-30' }),
    parcel({ id: 5, expectedFrom: '2026-12-29' }),
    parcel({ id: 6, status: 'problem' }),
    parcel({ id: 7, status: 'ready_for_pickup' }),
  ])
  assert.deepEqual(sorted.map(({ id }) => id), [7, 6, 5, 4, 3, 2, 1])
})

const now = new Date(2026, 11, 30, 23, 30)

test('near days have words', () => {
  assert.equal(formatDayText('2026-12-30', now), 'today')
  assert.equal(formatDayText('2026-12-31', now), 'tomorrow')
  assert.equal(formatDayText('2026-12-29', now), 'yesterday')
  assert.equal(formatDayText('2026-12-24', now), '24.\u00a0dec.')
  assert.equal(formatDayText('2027-01-02', now), '2.\u00a0jan. 2027')
})

test('one expected day is told from several', () => {
  assert.equal(expectedText(parcel({}), now), null)
  assert.equal(expectedText(parcel({ expectedFrom: '2026-12-31', expectedTo: '2026-12-31' }), now), 'tomorrow')
  assert.equal(
    expectedText(parcel({ expectedFrom: '2026-12-31', expectedTo: '2027-01-02' }), now),
    'tomorrow to 2.\u00a0jan. 2027',
  )
})

test('links in a mail have their whole address', () => {
  assert.deepEqual(mailPieces('Track it [link 1: https://a.example/…]\nbye', ['https://a.example/long']), [
    'Track it ',
    { href: 'https://a.example/long', host: 'a.example' },
    '\nbye',
  ])
})

test('what only looks like a link is not one', () => {
  assert.deepEqual(mailPieces('[link 9: x][link 1: y]', ['javascript:alert(1)']), ['[link 9]', '[link 1]'])
})
