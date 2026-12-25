import type { ReactNode } from 'react'
import { ConnectionError } from '../api/client.ts'
import type { Stock } from '../api/types.ts'
import { useConnection, whyNoChanges } from '../lib/connection.ts'
import { deliveryText, formatAmount, formatWhen, sentence, variantText } from '../lib/format.ts'
import { usePicture } from '../lib/pictures.ts'
import { Button } from './button.tsx'
import { Icon, type IconName } from './icons.tsx'

/**
 * A product picture. Shops photograph on white, so every picture sits on a light tile, in
 * dark mode too, and is multiplied into it. The white edges disappear.
 */
export function ProductImage({ src, size }: { src: string | null; size: 'small' | 'row' | 'medium' | 'large' }) {
  const { attempt, missing, failed } = usePicture(src)
  return (
    <span className="product-image" data-size={size}>
      {src && !missing ? (
        <img key={attempt} src={src} alt="" loading="lazy" decoding="async" onError={failed} />
      ) : (
        <Icon name="image" size={size === 'small' ? 20 : size === 'row' ? 24 : 28} />
      )}
    </span>
  )
}

/** An amount with the currency a step quieter than the number. */
export function Price({ dkk, className = '' }: { dkk: number; className?: string }) {
  return (
    <span className={`price ${className}`}>
      {formatAmount(dkk)}
      <span className="price-unit">{'\u00a0'}kr.</span>
    </span>
  )
}

/** The chosen colour, size or kind, under the name of an item. */
export function Variant({ of }: { of: string | null | undefined }) {
  return of ? <p className="variant-chosen">{variantText(of)}</p> : null
}

const stockText: Record<Stock, string> = {
  in_stock: 'In stock',
  out_of_stock: 'Out of stock',
  unknown: 'Stock unknown',
}

export function StockLabel({ stock, delivery }: { stock: Stock; delivery?: string | null }) {
  return (
    <span className="stock" data-stock={stock}>
      <span className="stock-dot" aria-hidden="true" />
      <span>
        {stockText[stock]}
        {delivery && stock !== 'out_of_stock' && <span className="stock-delivery">, {deliveryText(delivery)}</span>}
      </span>
    </span>
  )
}

export function PageHead({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <header className="page-head">
      <h1 tabIndex={-1}>{title}</h1>
      {children}
    </header>
  )
}

export function Note({
  kind = 'info',
  icon,
  children,
}: {
  kind?: 'info' | 'attention' | 'bad'
  icon?: IconName
  children: ReactNode
}) {
  return (
    <div className="note" data-kind={kind}>
      <Icon name={icon ?? (kind === 'info' ? 'info' : 'warning')} />
      <div>{children}</div>
    </div>
  )
}

/** Nothing to show, and what to do about it. With `page` it is all there is, so its title is the page's. */
export function Empty({
  title,
  children,
  action,
  page = false,
}: {
  title: string
  children: ReactNode
  action?: ReactNode
  page?: boolean
}) {
  return (
    <div className="empty">
      {page ? <h1 tabIndex={-1}>{title}</h1> : <h2>{title}</h2>}
      <p>{children}</p>
      {action && <div className="empty-action">{action}</div>}
    </div>
  )
}

/** Instead of a screen that could not be loaded and was never seen before. */
export function LoadError({ error, retry, what }: { error: Error; retry: () => void; what: string }) {
  const connection = useConnection()
  const text =
    connection === 'offline'
      ? `You're offline, and ${what} hasn't been opened on this device yet. It will load when you're back online.`
      : error.message
  return (
    <div className="empty" role="alert">
      <h2>Couldn't load {what}</h2>
      <p>{text}</p>
      <div className="empty-action">
        {connection === 'door' ? (
          <Button look="primary" icon="refresh" onClick={() => location.reload()}>
            Reload
          </Button>
        ) : (
          <Button look="primary" icon="refresh" onClick={retry}>
            Try again
          </Button>
        )}
      </div>
    </div>
  )
}

/** Shown above old data when a newer version could not be fetched. */
export function StaleNote({ error, at, retry }: { error: Error | null; at: number | null; retry: () => void }) {
  // Connection trouble already has its own banner.
  if (!error || error instanceof ConnectionError || at === null) return null
  return (
    <Note kind="attention">
      <p>
        {error.message} {sentence(`This is from ${formatWhen(new Date(at))}`)}
      </p>
      <Button size="small" onClick={retry}>
        Try again
      </Button>
    </Note>
  )
}

export function ConnectionBanner({ at }: { at: number | null }) {
  const connection = useConnection()
  return (
    <div aria-live="polite">
      {connection !== 'ok' && (
        <div className="banner">
          <Icon name={connection === 'door' ? 'info' : 'offline'} />
          <p>
            {whyNoChanges[connection]}
            {at !== null &&
              connection !== 'door' &&
              ` ${sentence(`Showing what was seen ${formatWhen(new Date(at))}`)}`}
          </p>
          {connection === 'door' && (
            <Button size="small" onClick={() => location.reload()}>
              Reload
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

/** A link that leaves Shopcom, in a new tab. */
export function ShopLink({
  href,
  children,
  className = 'link',
  label,
}: {
  href: string
  children: ReactNode
  className?: string
  label?: string
}) {
  return (
    <a className={className} href={href} target="_blank" rel="noopener noreferrer" aria-label={label}>
      <span>{children}</span>
      <Icon name="external" size={16} />
      {!label && <span className="hidden"> (opens the shop)</span>}
    </a>
  )
}

/** Grey shapes in the place of what is coming. */
export function Skeleton({ width, height = 14 }: { width: number | string; height?: number }) {
  return <span className="skeleton" style={{ width, height }} />
}

export function Loading({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div aria-busy="true">
      <span className="hidden" role="status">
        Loading {label}
      </span>
      <div aria-hidden="true">{children}</div>
    </div>
  )
}
