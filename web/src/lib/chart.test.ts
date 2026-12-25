import assert from 'node:assert/strict'
import { test } from 'node:test'
import { changeMoments, dayTicks, priceAt, priceTicks, seriesColors, stepPath } from './chart.ts'

const day = (n: number) => new Date(Date.UTC(2026, 11, n)).toISOString()
const series = (shopId: string, ...points: [number, number][]) => ({
  shopId,
  shopName: shopId,
  points: points.map(([n, priceDkk]) => ({ at: day(n), priceDkk })),
})

test('price ticks are round and cover the prices', () => {
  assert.deepEqual(priceTicks(29200, 35900), [27500, 30000, 32500, 35000, 37500])
  for (const [low, high] of [
    [29200, 29200],
    [100, 100],
    [0, 0],
    [269900, 315600],
    [4995, 1000000],
  ] as const) {
    const ticks = priceTicks(low, high)
    assert.ok(ticks[0]! <= low && ticks.at(-1)! >= high, `${low}-${high}: ${ticks.join()}`)
    assert.ok(ticks.length >= 2 && ticks.length <= 6, `${low}-${high}: ${ticks.join()}`)
  }
})

test('day ticks include both ends and never repeat a day', () => {
  assert.equal(dayTicks(0, 86_400_000, 5).length, 2)
  assert.deepEqual(
    dayTicks(0, 40 * 86_400_000, 5).map((ms) => ms / 86_400_000),
    [0, 10, 20, 30, 40],
  )
})

test('a price holds until the next one', () => {
  const one = series('a', [1, 100], [5, 80])
  assert.equal(priceAt(one, Date.parse(day(4))), 100)
  assert.equal(priceAt(one, Date.parse(day(5))), 80)
  assert.equal(priceAt(one, Date.parse(day(1)) - 1), null)
  assert.equal(
    stepPath(
      one,
      Date.parse(day(9)),
      (ms) => new Date(ms).getUTCDate(),
      (price) => price,
    ),
    'M1.0 100.0H5.0V80.0H9.0',
  )
})

test('moments are shared and sorted', () => {
  const now = Date.parse(day(9))
  assert.deepEqual(changeMoments([series('a', [5, 1], [1, 2]), series('b', [5, 3])], now), [
    Date.parse(day(1)),
    Date.parse(day(5)),
    now,
  ])
})

test('a shop keeps its colour', () => {
  const both = seriesColors([series('proshop'), series('elfa'), series('computersalg')])
  assert.equal(both.get('proshop'), seriesColors([series('proshop')]).get('proshop'))
  assert.equal(new Set(both.values()).size, 3)
})
