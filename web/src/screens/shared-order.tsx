import { useCallback, useEffect, useState } from 'react'
import { ApiError, get } from '../api/client.ts'
import type { SharedLine, SharedOrder } from '../api/types.ts'
import { formatDate, formatDkk, itemTitle, keepUnits } from '../lib/format.ts'
import { Empty, LoadError, Loading, Price, ProductImage, ShopLink, Skeleton, Variant } from '../ui/bits.tsx'

/**
 * One order, for the person who was asked to buy it. It works the same for every shop: open
 * each product and put it in the basket there. It is shown without a login and outside the
 * rest of the app, so it only uses what the link itself gives.
 */
export function SharedOrderPage({ token }: { token: string }) {
  const [order, setOrder] = useState<SharedOrder | null>(null)
  const [error, setError] = useState<Error | null>(null)
  const load = useCallback(
    () => get<SharedOrder>(`/shared/${encodeURIComponent(token)}`).then(setOrder, setError),
    [token],
  )
  useEffect(() => void load(), [load])
  const retry = () => {
    setError(null)
    void load()
  }
  useEffect(() => {
    document.title = order ? `Order from ${order.shopName}` : 'Shared order'
  }, [order])

  return (
    <main className="shared-order">
      {order ? (
        <Order order={order} />
      ) : error instanceof ApiError && error.code === 'not_found' ? (
        <Empty page title="This link doesn't work any more">
          The order is no longer shared. Ask the person who sent you the link for a new one.
        </Empty>
      ) : error ? (
        <>
          <h1>Shared order</h1>
          <LoadError error={error} retry={retry} what="the order" />
        </>
      ) : (
        <Loading label="the order">
          <Skeleton width="60%" height={32} />
        </Loading>
      )}
    </main>
  )
}

function Order({ order }: { order: SharedOrder }) {
  return (
    <>
      <header>
        <h1>Order from {order.shopName}</h1>
        <p className="shared-order-intro">
          Open each product, and add the quantity shown here to the basket at {order.shopName}. Then check out there.
        </p>
      </header>
      <article className="sheet" aria-label={`Products from ${order.shopName}`}>
        <ul>
          {order.lines.map((line, index) => (
            // A shared order never changes, so the place of a line is its name.
            // oxlint-disable-next-line react/no-array-index-key
            <Line key={index} line={line} shopName={order.shopName} />
          ))}
        </ul>
        <dl className="order-sums">
          <div>
            <dt>Products</dt>
            <dd>{formatDkk(order.itemsDkk)}</dd>
          </div>
          <div>
            <dt>Shipping{order.shippingEstimate && ', estimate'}</dt>
            <dd className={order.shippingEstimate ? 'estimate' : undefined}>
              {order.shippingDkk === 0 ? 'Free' : formatDkk(order.shippingDkk)}
            </dd>
          </div>
        </dl>
        <div className="order-head shared-order-total">
          <h2>Total</h2>
          <Price dkk={order.totalDkk} />
        </div>
      </article>
      <p className="shared-order-foot">
        Prices include VAT and are from {formatDate(order.sharedAt)}. The shop may have changed them since. This page can
        be opened until {formatDate(order.expiresAt)}.
      </p>
    </>
  )
}

function Line({ line, shopName }: { line: SharedLine; shopName: string }) {
  return (
    <li className="order-line">
      <ProductImage src={line.imageUrl} size="medium" />
      <div className="order-line-text">
        <p className="shared-order-name">{keepUnits(line.name)}</p>
        <Variant of={line.variant} />
        <p className="order-line-facts">
          <span className="shared-order-quantity">Quantity: {line.quantity}</span>
          {line.estimate && <span className="estimate">Estimate, old price</span>}
        </p>
      </div>
      {line.url ? (
        <ShopLink className="button shared-order-open" href={line.url} label={`Open at ${shopName}: ${itemTitle(line)}`}>
          Open<span className="on-computer"> at {shopName}</span>
        </ShopLink>
      ) : (
        <p className="shared-order-foot shared-order-open">No link. Search for it at {shopName}.</p>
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
