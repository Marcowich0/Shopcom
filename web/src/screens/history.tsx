import { useState } from 'react'
import { Link } from 'react-router'
import { filePurchase, undoPurchase } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import type { Purchase, PurchasesResponse } from '../api/types.ts'
import { useBusy } from '../lib/busy.ts'
import { formatDate, formatDkk, formatMonth, formatTime, itemTitle, keepUnits } from '../lib/format.ts'
import { keepFocus } from '../lib/focus.ts'
import { Empty, LoadError, Loading, PageHead, Price, ProductImage, ShopLink, Skeleton, StaleNote, Variant } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { toast } from '../ui/toast.ts'
import { useLabelFilter } from '../lib/filter.ts'
import { buyerNames, inProject, isFiltering, type LabelFilter, noFilter, ofBuyer } from '../lib/labels.ts'
import { FilterFields, LabelsButton, LabelsDialog } from './labels.tsx'

export function HistoryScreen() {
  const { data, error, at } = useData<PurchasesResponse>('/purchases')
  const retry = () => void store.fetch('/purchases')
  const [filter, setFilter] = useLabelFilter()
  const filtering = isFiltering(filter)
  const labelled =
    filtering ||
    data?.purchases.some(({ buyer, lines }) => buyer === 'company' || lines.some((line) => line.project !== null))
  const shown = data ? data.purchases.flatMap((purchase) => shownOf(purchase, filter)) : []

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
          <>
            {labelled && (
              <div className="history-filter">
                <FilterFields filter={filter} onChange={setFilter} />
              </div>
            )}
            {shown.length === 0 && (
              <div className="list-none">
                <p role="status">Nothing was bought for this project and buyer.</p>
                <Button
                  onClick={() => {
                    setFilter(noFilter)
                    keepFocus()
                  }}
                >
                  Show everything
                </Button>
              </div>
            )}
            {byMonth(shown).map(({ month, purchases, totalDkk }) => (
              <section className="month" key={month}>
                <header>
                  <h2>{month}</h2>
                  <p>{formatDkk(totalDkk)}</p>
                </header>
                {purchases.map((purchase) => (
                  <PurchaseCard key={purchase.id} purchase={purchase} />
                ))}
              </section>
            ))}
          </>
        )
      ) : error ? (
        <LoadError error={error} retry={retry} what="the history" />
      ) : (
        <HistorySkeleton />
      )}
    </div>
  )
}

/** `partOfDkk` is what the whole order cost, when only the items of one project are shown. */
type Shown = Purchase & { partOfDkk?: number }

function shownOf(purchase: Purchase, filter: LabelFilter): Shown[] {
  if (!ofBuyer(purchase.buyer, filter)) return []
  if (filter.project === null) return [purchase]
  const lines = purchase.lines.filter((line) => inProject(line.project, filter))
  if (lines.length === 0) return []
  const itemsDkk = lines.reduce((sum, line) => sum + line.totalDkk, 0)
  return [{ ...purchase, lines, totalDkk: itemsDkk, partOfDkk: purchase.totalDkk }]
}

function byMonth(purchases: Shown[]) {
  const months: { month: string; purchases: Shown[]; totalDkk: number }[] = []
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

function PurchaseCard({ purchase }: { purchase: Shown }) {
  const [busy, run] = useBusy()
  // The item whose project is being corrected, or the buyer of the whole order.
  const [filing, setFiling] = useState<Purchase['lines'][number] | 'buyer' | null>(null)
  const { partOfDkk } = purchase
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
          <button type="button" className="labels labels-button purchase-buyer" onClick={() => setFiling('buyer')}>
            <span className="label-project">{buyerNames[purchase.buyer]}</span>
            <span className="hidden">: change who bought this at {purchase.shopName}</span>
          </button>
        </div>
        <Price dkk={purchase.totalDkk} />
      </header>
      <ul>
        {purchase.lines.map((line) => (
          <li className="purchase-line" key={line.itemId}>
            <ProductImage src={line.imageUrl} size="small" />
            <div>
              <p className="purchase-name">{keepUnits(line.name)}</p>
              <Variant of={line.variant} />
              <LabelsButton project={line.project} name={line.name} onClick={() => setFiling(line)} />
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
        <p>
          {partOfDkk !== undefined
            ? `From an order of ${formatDkk(partOfDkk)} with shipping`
            : purchase.shippingDkk === 0
              ? 'Free shipping'
              : `Shipping ${formatDkk(purchase.shippingDkk)}`}
        </p>
        {purchase.canUndo && partOfDkk === undefined && (
          <Button size="small" busy={busy} writes onClick={() => void undo()}>
            Undo<span className="hidden"> the purchase from {purchase.shopName}</span>
          </Button>
        )}
      </footer>
      {filing === 'buyer' ? (
        <LabelsDialog
          title="Buyer"
          name={`${purchase.shopName}, ${formatDate(purchase.at)}`}
          labels={{ buyer: purchase.buyer }}
          onSave={async ({ buyer }) => buyer && filePurchase(purchase.id, { buyer })}
          onClose={() => setFiling(null)}
        />
      ) : (
        filing && (
          <LabelsDialog
            title="Project"
            name={itemTitle(filing)}
            labels={{ project: filing.project }}
            onSave={({ project }) =>
              filePurchase(purchase.id, { lines: [{ itemId: filing.itemId, projectId: project?.id ?? null }] })
            }
            onClose={() => setFiling(null)}
          />
        )
      )}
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
