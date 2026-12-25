import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  count,
  deliveryText,
  formatDate,
  formatDkk,
  formatDkkShort,
  formatMoney,
  formatWhen,
  keepUnits,
  parseDkk,
  shorten,
  unitPriceAt,
  variantText,
} from './format.ts'

const plain = (text: string) => text.replaceAll('\u00a0', ' ')

test('amounts use Danish marks', () => {
  assert.equal(plain(formatDkk(123450)), '1.234,50 kr.')
  assert.equal(plain(formatDkk(5)), '0,05 kr.')
  assert.equal(plain(formatDkkShort(5000)), '50 kr.')
  assert.equal(plain(formatDkkShort(4950)), '49,50 kr.')
  assert.equal(plain(formatDkk(-2000)), '\u221220,00 kr.')
  assert.equal(plain(formatMoney({ minor: 1999, currency: 'EUR' })), '€19,99')
  assert.equal(plain(formatMoney({ minor: 21900, currency: 'SEK' })), '219,00 SEK')
  assert.equal(plain(formatMoney({ minor: 49840, currency: 'DKK' })), '498,40 kr.')
  assert.equal(plain(formatMoney({ minor: 2500, currency: 'JPY' })), '2.500 JPY')
})

test('a variant reads as a list', () => {
  assert.equal(variantText('Black (10101) / Refill / 1 kg'), 'Black (10101), Refill, 1 kg')
})

test('the unit price follows the quantity, unless it was typed', () => {
  const offer = {
    priceDkk: 100,
    manual: false,
    quantityPrices: [
      { from: 4, priceDkk: 90 },
      { from: 10, priceDkk: 80 },
    ],
  }
  assert.deepEqual(
    [1, 3, 4, 9, 10, 50].map((quantity) => unitPriceAt(offer, quantity)),
    [100, 100, 90, 90, 80, 80],
  )
  assert.equal(unitPriceAt({ ...offer, manual: true }, 10), 100)
  assert.equal(unitPriceAt({ ...offer, priceDkk: null }, 10), null)
})

test('typed amounts are read as øre', () => {
  const cases: [string, number | null][] = [
    ['1.234,50', 123450],
    ['1234,5', 123450],
    ['1234', 123400],
    ['1.234', 123400],
    ['1.234.567,89', 123456789],
    ['1,234.50', 123450],
    ['12.5', 1250],
    ['49.95', 4995],
    ['299,-', 29900],
    ['299.-', 29900],
    ['kr. 1.234,50', 123450],
    ['1 234,50 kr.', 123450],
    ['1.234,50\u00a0DKK', 123450],
    [' 0 ', 0],
    ['0,5', 50],
    ['', null],
    ['1,234', null],
    ['1.23.4', null],
    ['12.34,50', null],
    ['1,2,3', null],
    ['1.2345', null],
    ['-50', null],
    ['12 stk', null],
    ['999999999', null],
    [',50', null],
  ]
  for (const [input, expected] of cases) assert.equal(parseDkk(input), expected, JSON.stringify(input))
})

test('what is shown can be typed back', () => {
  for (const ore of [0, 5, 99, 100, 12345, 99999999]) assert.equal(parseDkk(formatDkk(ore)), ore)
})

test('dates have Danish order and English words', () => {
  const now = new Date(2026, 11, 25, 14, 30)
  assert.equal(plain(formatDate(new Date(2026, 11, 25))), '25. dec. 2026')
  assert.equal(plain(formatWhen(new Date(2026, 11, 25, 6, 5), now)), 'today 06:05')
  assert.equal(plain(formatWhen(new Date(2026, 11, 24, 23, 59), now)), 'yesterday 23:59')
  assert.equal(plain(formatWhen(new Date(2026, 11, 12), now)), '12. dec.')
  assert.equal(plain(formatWhen(new Date(2025, 4, 3), now)), '3. may 2025')
  assert.equal(formatWhen(new Date(2026, 11, 25, 14, 29, 30), now), 'just now')
  assert.equal(formatWhen(new Date(2026, 11, 25, 15, 0), now), 'today 15:00')
  assert.equal(formatWhen(new Date(2026, 11, 26, 4, 0), now), 'tomorrow 04:00')
})

test('units stay with their number', () => {
  assert.equal(
    keepUnits('SanDisk 128 GB, 24 V, 14.6 A, 5 m white'),
    'SanDisk 128\u00a0GB, 24\u00a0V, 14.6\u00a0A, 5\u00a0m white',
  )
  assert.equal(keepUnits('WD 40 mammoth 990 PRO'), 'WD 40 mammoth 990 PRO')
})

test('delivery times are in English', () => {
  assert.equal(deliveryText('14-21 hverdage'), '14\u201321 working days')
  assert.equal(deliveryText('1 hverdag'), '1 working day')
  assert.equal(deliveryText('Lead time 63 days, minimum order 10'), 'Lead time 63 days, minimum order 10')
})

test('long names are cut between words', () => {
  assert.equal(shorten('Logitech MX Master 3S'), 'Logitech MX Master 3S')
  assert.equal(
    shorten('SanDisk High Endurance microSDXC 100 MB/s 128 GB, black'),
    'SanDisk High Endurance microSDXC 100 MB/s\u2026',
  )
})

test('counts agree with their noun', () => {
  assert.equal(plain(count(1, 'order')), '1 order')
  assert.equal(plain(count(1200, 'match', 'matches')), '1.200 matches')
})
