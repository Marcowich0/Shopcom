import { Link } from 'react-router'
import { undoPurchase } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import type { Purchase, PurchasesResponse } from '../api/types.ts'
import { useBusy } from '../lib/busy.ts'
import { formatDate, formatDkk, formatMonth, formatTime, itemTitle, keepUnits } from '../lib/format.ts'
import { keepFocus } from '../lib/focus.ts'
import { Empty, LoadError, Loading, PageHead, Price, ProductImage, ShopLink, Skeleton, StaleNote, Variant } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { toast } from '../ui/toast.ts'

export function HistoryScreen() {
  const { data, error, at } = useData<PurchasesResponse>('/purchases')
  const retry = () => void store.fetch('/purchases')

  return (
    <div className="reading">
      <PageHead title="History" />
      <StaleNote error={data ? error : null} at={at} retry={retry} />
      {data ? (
        data.purchases.length === 0 ? (
          <Empty
            title="Nothing bought yet"
            action={
              <Link className="button" data-look="primary" to="/plan">
                See the buying plan
              </Link>
            }
          >
            When you have ordered from a shop, press Purchased in the buying plan. The items move here, with what you
            paid.
          </Empty>
        ) : (
          byMonth(data.purchases).map(({ month, purchases, totalDkk }) => (
            <section className="month" key={month}>
              <header>
                <h2>{month}</h2>
                <p>{formatDkk(totalDkk)}</p>
              </header>
              {purchases.map((purchase) => (
                <PurchaseCard key={purchase.id} purchase={purchase} />
              ))}
            </section>
          ))
        )
      ) : error ? (
        <LoadError error={error} retry={retry} what="the history" />
      ) : (
        <HistorySkeleton />
      )}
    </div>
  )
}

function byMonth(purchases: Purchase[]) {
  const months: { month: string; purchases: Purchase[]; totalDkk: number }[] = []
  for (const purchase of purchases) {
    const month = formatMonth(purchase.at)
    let last = months.at(-1)
    if (last?.month !== month) {
      last = { month, purchases: [], totalDkk: 0 }
      months.push(last)
    }
    last.purchases.push(purchase)
    last.totalDkk += purchase.totalDkk
  }
  return months
}

function PurchaseCard({ purchase }: { purchase: Purchase }) {
  const [busy, run] = useBusy()
  const undo = async () => {
    keepFocus()
    if (await run(() => undoPurchase(purchase.id))) {
      toast(`What you bought at ${purchase.shopName} is back on the list.`)
    }
  }
  return (
    <article className="sheet order">
      <header className="order-head">
        <div>
          <h3>{purchase.shopName}</h3>
          <p className="purchase-date">
            <time dateTime={purchase.at}>
              {formatDate(purchase.at)} at {formatTime(purchase.at)}
            </time>
          </p>
        </div>
        <Price dkk={purchase.totalDkk} />
      </header>
      <ul>
        {purchase.lines.map((line, index) => (
          // Two lines can be the same product, and the list never changes.
          // oxlint-disable-next-line react/no-array-index-key
          <li className="purchase-line" key={index}>
            <ProductImage src={line.imageUrl} size="small" />
            <div>
              <p className="purchase-name">{keepUnits(line.name)}</p>
              <Variant of={line.variant} />
              {line.url && (
                <ShopLink href={line.url} label={`Open at ${purchase.shopName}: ${itemTitle(line)}`}>
                  Open
                </ShopLink>
              )}
            </div>
            <div className="purchase-price">
              <Price dkk={line.totalDkk} />
              {line.quantity > 1 && (
                <p>
                  {line.quantity} × {formatDkk(line.unitDkk)}
                </p>
              )}
            </div>
          </li>
        ))}
      </ul>
      <footer className="purchase-foot">
        <p>{purchase.shippingDkk === 0 ? 'Free shipping' : `Shipping ${formatDkk(purchase.shippingDkk)}`}</p>
        {purchase.canUndo && (
          <Button size="small" busy={busy} writes onClick={() => void undo()}>
            Undo<span className="hidden"> the purchase from {purchase.shopName}</span>
          </Button>
        )}
      </footer>
    </article>
  )
}

function HistorySkeleton() {
  return (
    <Loading label="the history">
      <div className="month">
        <Skeleton width={160} height={20} />
        {[2, 1].map((lines) => (
          <div className="sheet order" key={lines}>
            <div className="order-head">
              <Skeleton width={120} height={20} />
              <Skeleton width={90} height={20} />
            </div>
            {Array.from({ length: lines }, (_, line) => (
              <div className="purchase-line" key={line}>
                <Skeleton width={48} height={48} />
                <Skeleton width="70%" height={16} />
                <Skeleton width={70} height={16} />
              </div>
            ))}
          </div>
        ))}
      </div>
    </Loading>
  )
}
