import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router'
import { changeItem, purchase, shareOrder, undoPurchase } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import type {
  ItemsResponse,
  ItemSummary,
  Plan,
  PlanComparison,
  PlanGroup,
  PlanLine,
  PlanOrder,
  PlanTip,
  PlanUnavailable,
  ProjectRef,
  Share,
} from '../api/types.ts'
import { count, formatDate, formatDkk, formatDkkShort, itemTitle, keepUnits } from '../lib/format.ts'
import { keepFocus, sameInNextRow } from '../lib/focus.ts'
import {
  Empty,
  LoadError,
  Loading,
  Note,
  PageHead,
  Price,
  ProductImage,
  ShopLink,
  Skeleton,
  StaleNote,
  StockLabel,
  Variant,
} from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Icon } from '../ui/icons.tsx'
import { toast, toastError } from '../ui/toast.ts'
import { LabelsText } from './labels.tsx'
import { SharedOrders, ShareDialog } from './share-order.tsx'
import { groupNames, groupTitle, savingOf, shippingText } from './plan-text.ts'

export function PlanScreen() {
  const { data, error, at, outdated } = useData<Plan>('/plan')
  const items = useData<ItemsResponse>('/items')
  const retry = () => void store.fetch('/plan')
  const refresh = items.data?.refresh
  // What was refused, because the plan on screen was not the newest.
  const [refused, setRefused] = useState<Refusal | null>(null)

  if (!data) {
    return (
      <>
        <PageHead title="Buying plan" />
        {error ? <LoadError error={error} retry={retry} what="the buying plan" /> : <PlanSkeleton />}
      </>
    )
  }

  const groups = data.groups.filter((group) => group.orders.length > 0)
  const unavailable = data.groups.flatMap((group) => group.unavailable)
  const updating = outdated && !error
  const listed: Listed = new Map(items.data?.items.map((item) => [item.id, item]))
  return (
    <>
      <PageHead title="Buying plan">
        {refresh?.running && (
          <p className="page-status" role="status">
            <span className="pulse" /> Checking prices, {refresh.done} of {refresh.total}. The plan may still change.
          </p>
        )}
      </PageHead>
      <StaleNote error={error} at={at} retry={retry} />
      {refused && <Refused of={refused} />}
      {groups.length === 0 && unavailable.length === 0 ? (
        <Empty
          title="Nothing to buy"
          action={
            <Link className="button" data-look="primary" to="/">
              Go to the list
            </Link>
          }
        >
          The plan covers what is under Buy now on the list. Add something there, and the cheapest way to order it shows
          up here.
        </Empty>
      ) : (
        <>
          {groups.length === 0 && <p className="section-text">Nothing can be ordered yet. This is what is missing.</p>}
          {groups.map((group) => (
            <GroupPlan
              key={groupTitle(group)}
              group={group}
              updating={updating}
              // The first total says that it is not all of the list.
              leftOut={group === groups[0] ? unavailable.length : 0}
              listed={listed}
              onRefused={setRefused}
            />
          ))}
          <Unavailable items={unavailable} listed={listed} />
        </>
      )}
      <SharedOrders />
    </>
  )
}

type Refusal = { shopName: string; button: 'Purchased' | 'Share' }

/** Nothing was recorded or shared. The plan below is the new one. */
function Refused({ of: { shopName, button } }: { of: Refusal }) {
  const note = useRef<HTMLDivElement>(null)
  // In braces: some browsers answer with a promise, which an effect must not return.
  useEffect(() => {
    note.current?.scrollIntoView({ block: 'nearest' })
  }, [])
  return (
    <div role="alert" className="plan-refused" ref={note}>
      <Note kind="attention">
        <p>
          <strong>
            The plan has changed, so the order from {shopName} was not{' '}
            {button === 'Share' ? 'shared' : 'moved to History'}.
          </strong>{' '}
          A price, a quantity or the stock is different now. Look at the new plan below, then press {button} again.
        </p>
      </Note>
    </div>
  )
}

/** The items on the list, for what the plan itself doesn't say about them. */
type Listed = Map<number, ItemSummary>

function GroupPlan({
  group,
  updating,
  leftOut,
  listed,
  onRefused,
}: {
  group: PlanGroup
  updating: boolean
  leftOut: number
  listed: Listed
  onRefused: (refusal: Refusal | null) => void
}) {
  const title = groupTitle(group)
  return (
    <section className="plan-group" aria-label={title}>
      <header className="plan-group-head">
        <h2>{title}</h2>
        {group.group !== 'compare' ? (
          <p>Only sold by {groupNames[group.group]}, so it's ordered on its own.</p>
        ) : (
          group.buyer === 'company' && <p>Order these apart from your personal items.</p>
        )}
      </header>
      <div className="plan-orders">
        {group.orders.map((order) => (
          <OrderCard
            key={order.shopId}
            order={order}
            group={group}
            updating={updating}
            listed={listed}
            onRefused={onRefused}
          />
        ))}
      </div>
      <div className="plan-side">
        {(group.group === 'compare' || group.orders.length > 1) && (
          <Total group={group} updating={updating} leftOut={leftOut} />
        )}
        {!group.proven && (
          <Note>
            <p>
              There were too many combinations to check them all in time. This is the cheapest found, but a slightly
              cheaper one may exist.
            </p>
          </Note>
        )}
        <Comparisons comparisons={group.comparisons} />
        <Tips tips={group.tips} listed={listed} />
      </div>
    </section>
  )
}

function Total({ group, updating, leftOut }: { group: PlanGroup; updating: boolean; leftOut: number }) {
  const saving = savingOf(group)
  const shippingEstimate = group.orders.some((order) => order.shippingEstimate)
  return (
    <div className="tag total" data-outdated={updating || undefined}>
      <h3 className="tag-label">Total for {count(group.orders.length, 'order')}</h3>
      <p className="tag-sum">
        <Price dkk={group.totalDkk} className="tag-total" />
        {updating && <span className="tag-updating">Updating…</span>}
      </p>
      {saving > 0 && <p className="total-saving">You save {formatDkkShort(saving)}</p>}
      <dl className="total-parts">
        <div>
          <dt>Items</dt>
          <dd>{formatDkk(group.itemsDkk)}</dd>
        </div>
        <div>
          <dt>Shipping{shippingEstimate && ', estimate'}</dt>
          <dd>{group.shippingDkk === 0 ? 'Free' : formatDkk(group.shippingDkk)}</dd>
        </div>
      </dl>
      <p className="total-vat">
        With VAT.{group.estimate && ' Some prices or shipping are estimates, marked below their shop.'}
      </p>
      {leftOut > 0 && (
        <p className="total-left-out">
          <a href="#left-out">{count(leftOut, 'item')} on the list can't be ordered yet</a>
        </p>
      )}
    </div>
  )
}

function OrderCard({
  order,
  group,
  updating,
  listed,
  onRefused,
}: {
  order: PlanOrder
  group: PlanGroup
  updating: boolean
  listed: Listed
  onRefused: (refusal: Refusal | null) => void
}) {
  const [busy, setBusy] = useState(false)
  const [sharing, setSharing] = useState(false)
  const [shared, setShared] = useState<Share | null>(null)
  const title = `order-${group.buyer}-${group.group}-${order.shopId}`
  const pieces = order.lines.reduce((sum, line) => sum + line.quantity, 0)

  const buy = async () => {
    setBusy(true)
    keepFocus()
    try {
      const made = await purchase(group, order)
      onRefused(null)
      toast(`${count(order.lines.length, 'item')} from ${order.shopName} moved to History.`, {
        action: {
          label: 'Undo',
          run: () => void undoPurchase(made.id).then(() => toast('Back on the list.'), toastError),
        },
      })
    } catch (error) {
      setBusy(false)
      refusedOr(error, 'Purchased')
    }
  }

  const refusedOr = (error: unknown, button: Refusal['button']) => {
    if (error instanceof ApiError && error.code === 'conflict') onRefused({ shopName: order.shopName, button })
    else toastError(error)
    store.invalidate('/plan', '/items')
  }

  const share = async () => {
    setSharing(true)
    try {
      setShared(await shareOrder(group, order))
      onRefused(null)
    } catch (error) {
      refusedOr(error, 'Share')
    } finally {
      setSharing(false)
    }
  }

  return (
    <article className="sheet order" aria-labelledby={title}>
      <header className="order-head">
        <h3 id={title}>{order.shopName}</h3>
        <Price dkk={order.totalDkk} />
      </header>
      <ul>
        {order.lines.map((line) => (
          <OrderLine key={line.itemId} line={line} shopName={order.shopName} project={listed.get(line.itemId)?.project} />
        ))}
      </ul>
      <dl className="order-sums">
        <div>
          <dt>{count(pieces, 'piece')}</dt>
          <dd>{formatDkk(order.itemsDkk)}</dd>
        </div>
        <div>
          <dt>
            Shipping
            <span className="order-shipping">{shippingText(order)}</span>
          </dt>
          <dd className={order.shippingEstimate ? 'estimate' : undefined}>
            {order.shippingDkk === 0 ? 'Free' : formatDkk(order.shippingDkk)}
          </dd>
        </div>
      </dl>
      <footer className="order-foot">
        <p>Ordered it at {order.shopName}?</p>
        <div className="order-actions">
          <Button icon="share" busy={sharing} aria-disabled={updating} writes onClick={() => void share()}>
            Share
          </Button>
          <Button look="primary" icon="check" busy={busy} aria-disabled={updating} writes onClick={() => void buy()}>
            Purchased
          </Button>
        </div>
      </footer>
      {shared && <ShareDialog share={shared} onClose={() => setShared(null)} />}
    </article>
  )
}

function OrderLine({
  line,
  shopName,
  project,
}: {
  line: PlanLine
  shopName: string
  project: ProjectRef | null | undefined
}) {
  return (
    <li className="order-line">
      <ProductImage src={line.imageUrl} size="medium" />
      <div className="order-line-text">
        <Link to={`/items/${line.itemId}`} className="item-name">
          {keepUnits(line.name)}
        </Link>
        <Variant of={line.variant} />
        {project && <LabelsText of={{ project, buyer: 'personal' }} />}
        <p className="order-line-facts">
          <StockLabel stock={line.stock} delivery={line.delivery} />
          {line.manual && line.priceAt && <span>Price typed {formatDate(line.priceAt)}</span>}
          {line.estimate && !line.manual && (
            <span className="estimate">
              {line.priceAt ? `Estimate, price from ${formatDate(line.priceAt)}` : 'Estimate, old price'}
            </span>
          )}
        </p>
      </div>
      {line.url && (
        <ShopLink href={line.url} label={`Open at ${shopName}: ${itemTitle(line)}`}>
          Open<span className="on-computer"> at {shopName}</span>
        </ShopLink>
      )}
      <div className="order-line-price">
        <Price dkk={line.totalDkk} />
        {line.quantity > 1 && (
          <p>
            {line.quantity} × {formatDkk(line.unitDkk)}
          </p>
        )}
      </div>
    </li>
  )
}

function Comparisons({ comparisons }: { comparisons: PlanComparison[] }) {
  if (comparisons.length === 0) return null
  return (
    <section className="side-block">
      <h3>Compared with other ways</h3>
      <ul className="comparisons">
        {comparisons.map((other) => (
          <li key={`${other.kind}-${other.shopName}`}>
            <div>
              <p className="comparison-name">
                {other.kind === 'single_shop' ? `Everything at ${other.shopName}` : 'Cheapest shop for each item'}
              </p>
              <p className="comparison-text">{count(other.orderCount, 'order')}</p>
            </div>
            <div className="comparison-price">
              <p>{formatDkk(other.totalDkk)}</p>
              <p className="comparison-text">
                {other.savingDkk > 0 ? `${formatDkkShort(other.savingDkk)} more` : 'the same'}
              </p>
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

function Tips({ tips, listed }: { tips: PlanTip[]; listed: Listed }) {
  if (tips.length === 0) return null
  return (
    <section className="side-block">
      <h3>Worth adding now</h3>
      <ul className="tips">
        {tips.map((tip) => (
          <TipRow key={`${tip.itemId}-${tip.shopId}`} tip={tip} variant={listed.get(tip.itemId)?.variant ?? null} />
        ))}
      </ul>
    </section>
  )
}

function TipRow({ tip, variant }: { tip: PlanTip; variant: string | null }) {
  const [busy, setBusy] = useState(false)
  const add = async (button: HTMLElement) => {
    const next = sameInNextRow(button)
    setBusy(true)
    try {
      await changeItem(tip.itemId, { priority: 'now' })
      keepFocus(next)
      toast(`Moved ${itemTitle({ name: tip.name, variant })} to Buy now.`, {
        action: {
          label: 'Undo',
          run: () => void changeItem(tip.itemId, { priority: 'later' }).catch(toastError),
        },
      })
    } catch (error) {
      toastError(error)
    } finally {
      setBusy(false)
    }
  }
  return (
    <li className="tip">
      <ProductImage src={tip.imageUrl} size="small" />
      <div>
        <Link to={`/items/${tip.itemId}`} className="item-name">
          {keepUnits(tip.name)}
        </Link>
        <Variant of={variant} />
        <p>
          Add it now, from {tip.shopName}, and <strong>save {formatDkkShort(tip.savingDkk)}</strong> in shipping. The
          plan then costs{' '}
          {tip.extraDkk === 0
            ? 'the same'
            : `${formatDkkShort(Math.abs(tip.extraDkk))} ${tip.extraDkk < 0 ? 'less' : 'more'}`}
          .
        </p>
        <Button size="small" icon="plus" busy={busy} writes onClick={(event) => void add(event.currentTarget)}>
          Add to Buy now
        </Button>
      </div>
    </li>
  )
}

const reasons: Record<PlanUnavailable['reason'], { text: string; todo: string; hash: string }> = {
  out_of_stock: { text: 'Out of stock everywhere', todo: 'See shops', hash: '#prices' },
  no_price: { text: 'No price yet', todo: 'Enter a price', hash: '#prices' },
  needs_variant: { text: 'No variant chosen', todo: 'Choose a variant', hash: '#variant' },
}

function Unavailable({ items, listed }: { items: PlanUnavailable[]; listed: Listed }) {
  if (items.length === 0) return null
  return (
    <section className="left-out" id="left-out" aria-labelledby="left-out-title">
      <h2 id="left-out-title" tabIndex={-1}>Not in the plan</h2>
      <ul className="sheet">
        {items.map((item) => {
          const reason = reasons[item.reason]
          return (
            <li key={item.itemId}>
              <ProductImage src={item.imageUrl} size="small" />
              <div className="left-out-text">
                <p className="left-out-name">{keepUnits(item.name)}</p>
                <Variant of={listed.get(item.itemId)?.variant} />
                <LabelsText of={listed.get(item.itemId)} />
                <p className="left-out-reason">{reason.text}</p>
              </div>
              <Link className="item-todo" to={`/items/${item.itemId}${reason.hash}`}>
                {reason.todo}
                <span className="hidden"> for {item.name}</span>
                <Icon name="next" size={14} />
              </Link>
            </li>
          )
        })}
      </ul>
    </section>
  )
}

function PlanSkeleton() {
  return (
    <Loading label="the buying plan">
      <div className="plan-group">
        <div className="plan-orders">
          {[2, 1].map((lines) => (
            <div className="sheet order" key={lines}>
              <div className="order-head">
                <Skeleton width={120} height={20} />
                <Skeleton width={100} height={20} />
              </div>
              {Array.from({ length: lines }, (_, line) => (
                <div className="order-line" key={line}>
                  <Skeleton width={72} height={72} />
                  <div className="order-line-text">
                    <Skeleton width="80%" height={16} />
                    <Skeleton width="40%" />
                  </div>
                  <Skeleton width={70} height={16} />
                </div>
              ))}
            </div>
          ))}
        </div>
        <div className="plan-side">
          <div className="tag total" data-loading>
            <Skeleton width="50%" />
            <Skeleton width="80%" height={44} />
          </div>
        </div>
      </div>
    </Loading>
  )
}
