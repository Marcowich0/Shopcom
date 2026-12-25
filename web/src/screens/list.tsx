import { type FormEvent, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { changeItem, refreshAll } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import type { ItemsResponse, ItemSummary, Refresh } from '../api/types.ts'
import { type Adding, addLink, dismissAdding, useAdding } from '../lib/adding.ts'
import { useConnection } from '../lib/connection.ts'
import { count, formatDkk, formatWhen, keepUnits, shorten } from '../lib/format.ts'
import { findLink, hostOf } from '../lib/link.ts'
import { Empty, LoadError, Loading, PageHead, Price, ProductImage, Skeleton, StaleNote } from '../ui/bits.tsx'
import { Button, IconButton } from '../ui/button.tsx'
import { Stepper } from '../ui/field.tsx'
import { Icon } from '../ui/icons.tsx'
import { toast, toastError } from '../ui/toast.ts'
import { HandForm } from './hand-form.tsx'
import { PlanTag } from './plan-tag.tsx'

export function ListScreen() {
  const { data, error, at } = useData<ItemsResponse>('/items')
  const adding = useAdding()
  const [byHand, setByHand] = useState<{ url?: string } | null>(null)
  const field = useRef<HTMLInputElement>(null)
  const retry = () => void store.fetch('/items')

  const now = data?.items.filter((item) => item.priority === 'now') ?? []
  const later = data?.items.filter((item) => item.priority === 'later') ?? []

  return (
    <div className="list-page">
      <PageHead title="List">{data && data.items.length > 0 && <RefreshState refresh={data.refresh} />}</PageHead>
      <AddBar field={field} onByHand={() => setByHand({})} />
      {data && data.items.length > 0 && <PlanTag />}

      <div className="list-main">
        <StaleNote error={data ? error : null} at={at} retry={retry} />
        {adding.length > 0 && (
          <ul className="adding" aria-label="Being added">
            {adding.map((one) => (
              <AddingRow key={one.id} adding={one} onByHand={() => setByHand({ url: one.url })} />
            ))}
          </ul>
        )}
        {data ? (
          data.items.length === 0 ? (
            adding.length === 0 && (
              <Empty
                title="What do you need to buy?"
                action={
                  <Button look="primary" onClick={() => field.current?.focus()}>
                    Paste the first link
                  </Button>
                }
              >
                Paste a product link above. Shopcom reads the product, looks for it at other shops and works out where
                to buy it for the least.
              </Empty>
            )
          ) : (
            <>
              <Section title="Buy now" items={now} empty="Nothing to buy right now. Move something up from Later." />
              <Section
                title="Later"
                items={later}
                empty="Things you need, but not yet. They stay out of the buying plan."
              />
            </>
          )
        ) : error ? (
          <LoadError error={error} retry={retry} what="the list" />
        ) : (
          <ListSkeleton />
        )}
      </div>

      {byHand && <HandForm url={byHand.url} onClose={() => setByHand(null)} />}
    </div>
  )
}

/** Adds a link, and says what came of it. */
// oxlint-disable-next-line react/only-export-components
export function useAdd() {
  const navigate = useNavigate()
  return async (url: string) => {
    const added = await addLink(url)
    if (!added) return
    const { item, existed } = added
    const open = { label: 'Open', run: () => void navigate(`/items/${item.id}`) }
    if (existed) toast(`${shorten(item.name)} is already on your list.`, { action: open })
    else toast(`Added ${shorten(item.name)}.`, { action: open })
  }
}

function AddBar({ field, onByHand }: { field: React.RefObject<HTMLInputElement | null>; onByHand: () => void }) {
  const [text, setText] = useState('')
  const [problem, setProblem] = useState<string | null>(null)
  const writable = useConnection() === 'ok'
  const add = useAdd()

  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!writable) return
    const link = findLink(text)
    if (!link) {
      setProblem(text.trim() ? "That isn't a link. Copy the address of the product's page." : 'Paste a link first.')
      field.current?.focus()
      return
    }
    setText('')
    setProblem(null)
    void add(link)
  }

  return (
    <form className="add-bar" onSubmit={submit} noValidate>
      <label className="hidden" htmlFor="add-link">
        Product link
      </label>
      <div className="add-field">
        <Icon name="link" />
        <input
          ref={field}
          id="add-link"
          inputMode="url"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          enterKeyHint="go"
          placeholder={writable ? 'Paste a product link' : 'Adding needs a connection'}
          value={text}
          readOnly={!writable}
          aria-invalid={problem ? true : undefined}
          aria-describedby={problem ? 'add-problem' : undefined}
          onChange={(event) => {
            setText(event.target.value)
            setProblem(null)
          }}
        />
        <Button type="submit" look="primary" writes>
          Add
        </Button>
      </div>
      <Button look="quiet" icon="edit" className="add-by-hand" writes onClick={onByHand}>
        Add by hand
      </Button>
      <p className="add-problem" id="add-problem" role="alert">
        {problem}
      </p>
    </form>
  )
}

function AddingRow({ adding, onByHand }: { adding: Adding; onByHand: () => void }) {
  const { id, url, error } = adding
  const add = useAdd()
  const host = hostOf(url)
  if (!error) {
    return (
      <li className="adding-row" role="status">
        <span className="spinner" />
        <div>
          <p className="adding-title">Reading the page at {host}</p>
          <p className="adding-text">This can take a few seconds. You can add more meanwhile.</p>
        </div>
      </li>
    )
  }
  const code = error instanceof ApiError ? error.code : null
  // Trying again only helps when the shop or the network was the trouble.
  const again = code !== 'blocked' && code !== 'not_product' && code !== 'needs_key' && code !== 'invalid'
  return (
    <li className="adding-row" data-failed role="alert">
      <Icon name="warning" />
      <div>
        <p className="adding-title">Couldn't add the link from {host}</p>
        <p className="adding-text">{error.message}</p>
        <div className="adding-actions">
          <Button size="small" look="primary" writes onClick={onByHand}>
            Add it by hand
          </Button>
          {again && (
            <Button size="small" writes onClick={() => void add(url)}>
              Try again
            </Button>
          )}
        </div>
      </div>
      <IconButton icon="close" label={`Dismiss the link from ${host}`} onClick={() => dismissAdding(id)} />
    </li>
  )
}

function RefreshState({ refresh }: { refresh: Refresh }) {
  const [starting, setStarting] = useState(false)
  const start = async () => {
    setStarting(true)
    try {
      await refreshAll()
    } catch (error) {
      toastError(error)
    } finally {
      setStarting(false)
    }
  }
  const running = refresh.running || starting
  return (
    <div className="refresh">
      <p role="status">
        {refresh.running
          ? `Checking prices, ${refresh.done} of ${refresh.total}`
          : refresh.lastAt
            ? `Prices from ${formatWhen(refresh.lastAt)}`
            : 'Prices not checked yet'}
      </p>
      <Button size="small" icon="refresh" busy={running} writes onClick={() => void start()}>
        Refresh
      </Button>
    </div>
  )
}

function Section({ title, items, empty }: { title: string; items: ItemSummary[]; empty: string }) {
  return (
    <section className="list-section">
      <h2>
        {title} <span className="count">{items.length}</span>
      </h2>
      {items.length === 0 ? (
        <p className="list-empty">{empty}</p>
      ) : (
        <ul className="sheet">
          {items.map((item) => (
            <ItemRow key={item.id} item={item} />
          ))}
        </ul>
      )}
    </section>
  )
}

function ItemRow({ item }: { item: ItemSummary }) {
  const { id, name, best, quantity } = item
  const change = (patch: Parameters<typeof changeItem>[1]) => changeItem(id, patch).catch(toastError)
  const move = () => {
    const priority = item.priority === 'now' ? 'later' : 'now'
    void change({ priority })
    toast(`Moved ${shorten(name)} to ${priority === 'now' ? 'Buy now' : 'Later'}.`, {
      action: { label: 'Undo', run: () => void change({ priority: item.priority }) },
    })
  }

  return (
    <li className="item-row">
      <Link to={`/items/${id}`} tabIndex={-1} aria-hidden="true" className="item-image">
        <ProductImage src={item.imageUrl} size="medium" />
      </Link>
      <div className="item-text">
        <Link to={`/items/${id}`} className="item-name">
          {keepUnits(name)}
        </Link>
        <ItemStatusLine item={item} />
      </div>
      <div className="item-price">
        {best ? (
          <>
            <Price dkk={best.priceDkk} />
            <p className="item-shop">{best.shopName}</p>
            {quantity > 1 ? (
              <p className="item-total">{`${quantity} for ${formatDkk(best.priceDkk * quantity)}`}</p>
            ) : (
              best.estimate && <p className="item-total estimate">Old price</p>
            )}
          </>
        ) : (
          <p className="item-no-price">{item.status === 'searching' ? 'Looking…' : 'No price'}</p>
        )}
      </div>
      <div className="item-actions">
        <Stepper value={quantity} label={`Quantity of ${name}`} onChange={(next) => void change({ quantity: next })} />
        <Button look="quiet" size="small" writes icon={item.priority === 'now' ? 'lower' : 'raise'} onClick={move}>
          Move to {item.priority === 'now' ? 'Later' : 'Buy now'}
          <span className="hidden">: {name}</span>
        </Button>
      </div>
    </li>
  )
}

/** The one thing worth knowing about an item, or what it needs from Marc. */
function ItemStatusLine({ item }: { item: ItemSummary }) {
  const page = `/items/${item.id}`
  if (item.status === 'searching') {
    return (
      <p className="item-status">
        <span className="pulse" /> Searching shops
      </p>
    )
  }
  if (item.status === 'needs_variant') return <Todo to={`${page}#variant`}>Choose a variant</Todo>
  if (item.status === 'needs_price') return <Todo to={`${page}#prices`}>Enter a price</Todo>
  if (item.suggestionCount > 0) {
    return <Todo to={`${page}#matches`}>{count(item.suggestionCount, 'match', 'matches')} to check</Todo>
  }
  if (item.outOfStock)
    return (
      <p className="item-status" data-bad>
        Out of stock everywhere
      </p>
    )
  if (item.offerCount > 1) return <p className="item-status">Cheapest of {item.offerCount} shops</p>
  return <p className="item-status">{item.best?.manual ? 'Price typed by hand' : item.brand}</p>
}

function Todo({ to, children }: { to: string; children: React.ReactNode }) {
  return (
    <Link to={to} className="item-todo">
      {children}
      <Icon name="next" size={14} />
    </Link>
  )
}

function ListSkeleton() {
  return (
    <Loading label="the list">
      <div className="list-section">
        <Skeleton width={110} height={22} />
        <ul className="sheet">
          {[70, 52, 64, 45].map((width) => (
            <li className="item-row" key={width}>
              <Skeleton width={72} height={72} />
              <div className="item-text">
                <Skeleton width={`${width}%`} height={16} />
                <Skeleton width="30%" />
              </div>
              <div className="item-price">
                <Skeleton width={96} height={18} />
              </div>
            </li>
          ))}
        </ul>
      </div>
    </Loading>
  )
}
