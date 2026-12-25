// The sums behind the price history. Drawing is in src/screens/price-chart.tsx.

import type { PriceSeries } from '../api/types.ts'

/** Round numbers that cover the prices, three to five of them. */
export function priceTicks(low: number, high: number): number[] {
  // A flat line gets some room around it.
  const span = Math.max(high - low, high * 0.05, 100)
  const rough = span / 3
  const power = 10 ** Math.floor(Math.log10(rough))
  const step = [1, 2, 2.5, 5, 10].map((n) => n * power).find((n) => n >= rough) ?? rough
  const first = Math.max(0, Math.floor(low / step) * step)
  const ticks = [first]
  while ((ticks.at(-1) ?? 0) < high || ticks.length < 2) ticks.push((ticks.at(-1) ?? 0) + step)
  return ticks
}

/** Evenly spread days, first and last included. */
export function dayTicks(from: number, to: number, most: number): number[] {
  const days = Math.max(1, Math.round((to - from) / 86_400_000))
  const gaps = Math.max(1, Math.min(most - 1, days))
  return Array.from({ length: gaps + 1 }, (_, index) => from + ((to - from) * index) / gaps)
}

/** The price that held at a moment, or null before the first one was seen. */
export function priceAt(series: PriceSeries, moment: number): number | null {
  let price: number | null = null
  for (const point of series.points) {
    if (Date.parse(point.at) > moment) break
    price = point.priceDkk
  }
  return price
}

/** Every moment at which some price changed, oldest first, and now. */
export function changeMoments(all: PriceSeries[], now: number): number[] {
  const moments = new Set(all.flatMap((series) => series.points.map((point) => Date.parse(point.at))))
  return [...moments.add(now)].toSorted((a, b) => a - b)
}

/** A price holds until the next one, so the line goes in steps. */
export function stepPath(
  series: PriceSeries,
  now: number,
  x: (moment: number) => number,
  y: (price: number) => number,
): string {
  const [first, ...rest] = series.points
  if (!first) return ''
  const start = `M${x(Date.parse(first.at)).toFixed(1)} ${y(first.priceDkk).toFixed(1)}`
  const steps = rest.map((point) => `H${x(Date.parse(point.at)).toFixed(1)}V${y(point.priceDkk).toFixed(1)}`)
  return `${start}${steps.join('')}H${x(now).toFixed(1)}`
}

// A shop keeps its colour, whichever other shops are in the chart.
const shopOrder = ['computersalg', 'proshop', 'power', 'avcables', 'farnell', 'bambulab', 'aliexpress']
const colors = 6

export function seriesColors(all: PriceSeries[]): Map<string, number> {
  const taken = new Map<string, number>()
  for (const { shopId } of all) {
    const known = shopOrder.indexOf(shopId)
    if (known >= 0) taken.set(shopId, (known % colors) + 1)
  }
  for (const { shopId } of all) {
    if (taken.has(shopId)) continue
    const free = Array.from({ length: colors }, (_, index) => index + 1).find((n) => ![...taken.values()].includes(n))
    taken.set(shopId, free ?? colors)
  }
  return taken
}
