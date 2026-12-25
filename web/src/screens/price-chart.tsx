import { useEffect, useRef, useState } from 'react'
import type { PriceSeries } from '../api/types.ts'
import { changeMoments, dayTicks, priceAt, priceTicks, seriesColors, stepPath } from '../lib/chart.ts'
import { formatDate, formatDay, formatDkk, formatDkkShort } from '../lib/format.ts'

const height = 232
const pad = { top: 12, right: 10, bottom: 26, left: 62 }

export function PriceHistory({ history }: { history: PriceSeries[] }) {
  // Rendered once with one idea of now, so the line doesn't creep while reading it.
  const [now] = useState(Date.now)
  const all = history.filter((series) => series.points.length > 0)
  if (all.length === 0) return null
  const changed = all.some((series) => series.points.length > 1)

  return (
    <section className="item-section">
      <h2>Price history</h2>
      {changed ? (
        <Chart all={all} now={now} />
      ) : (
        <p className="section-text">
          {all
            .map((series) => {
              const point = series.points[0]
              return point ? `${formatDkk(point.priceDkk)} at ${series.shopName} since ${formatDate(point.at)}` : ''
            })
            .join('. ')}
          . No changes seen yet.
        </p>
      )}
      <details className="more">
        <summary>Show as a table</summary>
        <HistoryTable all={all} />
      </details>
    </section>
  )
}

function Chart({ all, now }: { all: PriceSeries[]; now: number }) {
  const frame = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  const [active, setActive] = useState<number | null>(null)

  useEffect(() => {
    if (!frame.current) return
    const observer = new ResizeObserver(([entry]) => setWidth(Math.round(entry?.contentRect.width ?? 0)))
    observer.observe(frame.current)
    return () => observer.disconnect()
  }, [])

  const moments = changeMoments(all, now)
  const from = moments[0] ?? now
  const prices = all.flatMap((series) => series.points.map((point) => point.priceDkk))
  const ticks = priceTicks(Math.min(...prices), Math.max(...prices))
  const low = ticks[0] ?? 0
  const high = ticks.at(-1) ?? 1
  const right = Math.max(pad.left + 1, width - pad.right)
  const bottom = height - pad.bottom
  const x = (moment: number) => pad.left + ((moment - from) / Math.max(1, now - from)) * (right - pad.left)
  const y = (price: number) => bottom - ((price - low) / (high - low)) * (bottom - pad.top)
  const colors = seriesColors(all)
  const color = (series: PriceSeries) => `var(--series-${colors.get(series.shopId)})`
  const moment = active === null ? null : (moments[active] ?? null)

  const nearest = (clientX: number) => {
    const box = frame.current?.getBoundingClientRect()
    if (!box) return
    const at = clientX - box.left
    let best = 0
    moments.forEach((other, index) => {
      if (Math.abs(x(other) - at) < Math.abs(x(moments[best] ?? 0) - at)) best = index
    })
    setActive(best)
  }

  const rows = moment === null ? [] : all.map((series) => ({ series, price: priceAt(series, moment) }))
  const spoken =
    moment === null
      ? 'Use the arrow keys to go through the changes'
      : `${formatDate(new Date(moment))}: ${rows
          .filter((row) => row.price !== null)
          .map((row) => `${row.series.shopName} ${formatDkk(row.price ?? 0)}`)
          .join(', ')}`

  return (
    <figure className="chart">
      {all.length > 1 && (
        <figcaption className="chart-legend">
          {all.map((series) => (
            <span key={series.shopId}>
              <span className="chart-key" style={{ background: color(series) }} />
              {series.shopName}
            </span>
          ))}
        </figcaption>
      )}
      <div
        ref={frame}
        className="chart-frame"
        style={{ height }}
        onPointerMove={(event) => nearest(event.clientX)}
        onPointerDown={(event) => nearest(event.clientX)}
        onPointerLeave={() => setActive(null)}
      >
        {width > 0 && (
          <svg width={width} height={height} aria-hidden="true">
            {ticks.map((tick) => (
              <g key={tick}>
                <line className="chart-grid" x1={pad.left} x2={right} y1={y(tick)} y2={y(tick)} />
                <text className="chart-text" x={pad.left - 10} y={y(tick)} dy="0.32em" textAnchor="end">
                  {formatDkkShort(tick)}
                </text>
              </g>
            ))}
            {dayTicks(from, now, width < 480 ? 3 : 5).map((day, index, days) => (
              <text
                key={day}
                className="chart-text"
                x={x(day)}
                y={height - 6}
                textAnchor={index === 0 ? 'start' : index === days.length - 1 ? 'end' : 'middle'}
              >
                {index === days.length - 1 ? 'today' : formatDay(new Date(day))}
              </text>
            ))}
            {moment !== null && <line className="chart-cross" x1={x(moment)} x2={x(moment)} y1={pad.top} y2={bottom} />}
            {all.map((series) => (
              <path key={series.shopId} className="chart-line" d={stepPath(series, now, x, y)} stroke={color(series)} />
            ))}
            {all.map((series) => {
              const price = priceAt(series, moment ?? now)
              return (
                price !== null && (
                  <circle
                    key={series.shopId}
                    className="chart-dot"
                    cx={x(moment ?? now)}
                    cy={y(price)}
                    r="4.5"
                    fill={color(series)}
                  />
                )
              )
            })}
          </svg>
        )}
        {/* A slider over the changes gives keyboards and screen readers what the pointer gets. */}
        <input
          type="range"
          className="chart-slider"
          aria-label="Price history"
          aria-valuetext={spoken}
          min={0}
          max={moments.length - 1}
          value={active ?? moments.length - 1}
          onChange={(event) => setActive(Number(event.target.value))}
          onFocus={(event) => event.target.matches(':focus-visible') && setActive(moments.length - 1)}
          onBlur={() => setActive(null)}
        />
        {moment !== null && (
          <div
            className="chart-tip"
            data-side={x(moment) > width / 2 ? 'left' : 'right'}
            style={{ left: x(moment) }}
            aria-hidden="true"
          >
            <p>{formatDate(new Date(moment))}</p>
            {rows.map(({ series, price }) => (
              <p key={series.shopId} className="chart-tip-row">
                <span className="chart-key" style={{ background: color(series) }} />
                <strong>{price === null ? 'No price yet' : formatDkk(price)}</strong>
                <span>{series.shopName}</span>
              </p>
            ))}
          </div>
        )}
      </div>
    </figure>
  )
}

function HistoryTable({ all }: { all: PriceSeries[] }) {
  const rows = all
    .flatMap((series) =>
      series.points.map((point, index) => ({
        ...point,
        shopId: series.shopId,
        shopName: series.shopName,
        change: index === 0 ? null : point.priceDkk - (series.points[index - 1]?.priceDkk ?? 0),
      })),
    )
    .toSorted((a, b) => Date.parse(b.at) - Date.parse(a.at))
  return (
    <table className="table">
      <thead>
        <tr>
          <th scope="col">Date</th>
          <th scope="col">Shop</th>
          <th scope="col" className="number">
            Price
          </th>
          <th scope="col" className="number">
            Change
          </th>
        </tr>
      </thead>
      <tbody>
        {rows.map((row) => (
          <tr key={`${row.shopId}-${row.at}`}>
            <td>{formatDate(row.at)}</td>
            <td>{row.shopName}</td>
            <td className="number">{formatDkk(row.priceDkk)}</td>
            <td className="number">
              {row.change === null ? 'First seen' : `${row.change > 0 ? '+' : ''}${formatDkk(row.change)}`}
            </td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}
