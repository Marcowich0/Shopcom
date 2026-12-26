import { type FormEvent, useId, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { changeItem, refreshAll } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import type { ItemsResponse, ItemSummary, Refresh } from '../api/types.ts'
import { type Adding, addLink, dismissAdding, useAdding } from '../lib/adding.ts'
import { useConnection } from '../lib/connection.ts'
import { keepFocus, sameInNextRow } from '../lib/focus.ts'
import { count, formatDkk, formatWhen, itemTitle, keepUnits } from '../lib/format.ts'
import { chooseLabels } from '../lib/labelling.ts'
import { useLabelFilter } from '../lib/filter.ts'
import { inProject, isFiltering, type LabelFilter, noFilter, ofBuyer } from '../lib/labels.ts'
import { findLink, hostOf } from '../lib/link.ts'
import { matchesSearch } from '../lib/variants.ts'
import { Empty, LoadError, Loading, PageHead, Price, ProductImage, Skeleton, StaleNote, Variant } from '../ui/bits.tsx'
import { Button, IconButton } from '../ui/button.tsx'
import { Stepper, TextInput } from '../ui/field.tsx'
import { Icon } from '../ui/icons.tsx'
import { toast, toastError } from '../ui/toast.ts'
import { toastAdded } from './added.ts'
import { HandForm } from './hand-form.tsx'
import { FilterFields, LabelsButton } from './labels.tsx'
import { PlanTag } from './plan-tag.tsx'

export function ListScreen() {
  const { data, error, at } = useData<ItemsResponse>('/items')
  const adding = useAdding()
  const [byHand, setByHand] = useState<{ url?: string } | null>(null)
  const field = useRef<HTMLInputElement>(null)
  const retry = () => void store.fetch('/items')
  const [filter, setFilter] = useLabelFilter()
  // What is added has no labels yet, and must not be hidden by them.
  const showAll = () => isFiltering(filter) && setFilter(noFilter)
  const openForm = (values: { url?: string }) => {
    showAll()
    setByHand(values)
  }

  return (
    <div className="list-page">
      <PageHead title="List">{data && data.items.length > 0 && <RefreshState refresh={data.refresh} />}</PageHead>
      <AddBar field={field} onAdd={showAll} onByHand={() => openForm({})} />
      {data && data.items.length > 0 && <PlanTag />}

      <div className="list-main">
        <StaleNote error={data ? error : null} at={at} retry={retry} />
        {adding.length > 0 && (
          <ul className="adding" aria-label="Being added">
            {adding.map((one) => (
              <AddingRow key={one.id} adding={one} onByHand={() => openForm({ url: one.url })} />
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
            <Items items={data.items} filter={filter} onFilter={setFilter} />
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
    toastAdded(item, existed, open)
  }
}

function AddBar({
  field,
  onAdd,
  onByHand,
}: {
  field: React.RefObject<HTMLInputElement | null>
  onAdd: () => void
  onByHand: () => void
}) {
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
    onAdd()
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
      <li className="adding-row">
        <span className="spinner" />
        <div role="status">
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
    <li className="adding-row" data-failed>
      <Icon name="warning" />
      <div>
        <div role="alert">
          <p className="adding-title">Couldn't add the link from {host}</p>
          <p className="adding-text">{error.message}</p>
        </div>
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
          : refresh.lastAt && `Prices from ${formatWhen(refresh.lastAt)}`}
      </p>
      <Button size="small" icon="refresh" busy={running} writes onClick={() => void start()}>
        Refresh
      </Button>
    </div>
  )
}

/** From this many items, looking for one takes longer than typing a part of its name. */
const manyItems = 13

function Items({
  items,
  filter,
  onFilter,
}: {
  items: ItemSummary[]
  filter: LabelFilter
  onFilter: (filter: LabelFilter) => void
}) {
  const [search, setSearch] = useState('')
  const long = items.length >= manyItems
  const wanted = long ? search.trim() : ''
  const filtering = isFiltering(filter)
  const labelled = filtering || items.some((item) => item.project || item.buyer === 'company')
  const found = items.filter(
    (item) =>
      inProject(item.project, filter) &&
      ofBuyer(item.buyer, filter) &&
      matchesSearch([item.name, item.variant, item.brand, item.best?.shopName, item.project?.name].join(' '), wanted),
  )
  const now = found.filter((item) => item.priority === 'now')
  const later = found.filter((item) => item.priority === 'later')
  const searching = wanted !== '' || filtering

  return (
    <>
      {(long || labelled) && (
        <div className="list-find">
          {long && (
            <span className="search-field">
              <Icon name="search" />
              <TextInput
                type="search"
                aria-label="Find in the list"
                placeholder={`Find in ${items.length} items`}
                autoComplete="off"
                value={search}
                onChange={setSearch}
              />
            </span>
          )}
          {labelled && <FilterFields filter={filter} onChange={onFilter} />}
          <p role="status">{searching && found.length > 0 && `${found.length} of ${count(items.length, 'item')}`}</p>
        </div>
      )}
      {searching && found.length === 0 && (
        <div className="list-none">
          <p role="status">
            {wanted
              ? `Nothing on the list matches “${wanted}”${filtering ? ' with this project and buyer' : ''}.`
              : 'Nothing on the list has this project and buyer.'}
          </p>
          <Button
            onClick={() => {
              setSearch('')
              onFilter(noFilter)
              keepFocus()
            }}
          >
            Show all {items.length} items
          </Button>
        </div>
      )}
      {(!searching || now.length > 0) && (
        <Section title="Buy now" items={now} empty="Nothing to buy right now. Move something up from Later." />
      )}
      {(!searching || later.length > 0) && (
        <Section title="Later" items={later} empty="Things you need, but not yet. They stay out of the buying plan." />
      )}
    </>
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
  const { id, name, best, quantity, priority } = item
  const [counting, setCounting] = useState(false)
  const stepper = useId()
  const change = (patch: Parameters<typeof changeItem>[1]) => changeItem(id, patch)
  const page = { to: `/items/${id}`, state: { fromList: true } }
  const other = priority === 'now' ? 'Later' : 'Buy now'

  const move = async (button: HTMLElement) => {
    keepFocus(sameInNextRow(button))
    try {
      await change({ priority: priority === 'now' ? 'later' : 'now' })
      toast(`Moved ${itemTitle(item)} to ${other}.`, {
        action: { label: 'Undo', run: () => void change({ priority }).catch(toastError) },
      })
    } catch (error) {
      toastError(error)
    }
  }

  return (
    <li className="item-row">
      <Link {...page} tabIndex={-1} aria-hidden="true" className="item-image">
        <ProductImage src={item.imageUrl} size="row" />
      </Link>
      <div className="item-text">
        <Link {...page} className="item-name">
          {keepUnits(name)}
        </Link>
        <Variant of={item.variant} />
        <LabelsButton project={item.project} buyer={item.buyer} name={name} onClick={() => chooseLabels(id)} />
      </div>
      <div className="item-price">
        {best ? (
          <>
            <Price dkk={best.priceDkk} />
            <p className="item-shop">{best.shopName}</p>
            {quantity > 1 && <p className="item-total">{`${quantity} for ${formatDkk(best.priceDkk * quantity)}`}</p>}
            {best.estimate && <p className="item-total estimate">Old price</p>}
          </>
        ) : (
          <p className="item-no-price">{item.status === 'searching' ? 'Looking…' : 'No price'}</p>
        )}
      </div>
      <ItemStatusLine item={item} />
      {/* A phone has room for the number alone, and opens the stepper below the row. */}
      <button
        type="button"
        className="item-count"
        aria-expanded={counting}
        aria-controls={stepper}
        aria-label={`Quantity of ${name}: ${quantity}`}
        onClick={() => setCounting(!counting)}
      >
        {quantity}
        <Icon name="down" size={14} />
      </button>
      <div className="item-stepper" id={stepper} data-open={counting || undefined}>
        <span aria-hidden="true">Quantity</span>
        <Stepper
          value={quantity}
          label={`Quantity of ${name}`}
          onChange={(next) => void change({ quantity: next }).catch(toastError)}
        />
      </div>
      <Button
        look="quiet"
        size="small"
        className="item-move"
        writes
        icon={priority === 'now' ? 'lower' : 'raise'}
        title={`Move to ${other}`}
        onClick={(event) => void move(event.currentTarget)}
      >
        Move to {other}
        <span className="hidden">: {name}</span>
      </Button>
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
  if (item.offerCount > 1) return <p className="item-status" data-minor>Cheapest of {item.offerCount} shops</p>
  const text = item.best?.manual ? 'Price typed by hand' : item.brand
  return text && <p className="item-status" data-minor>{text}</p>
}

function Todo({ to, children }: { to: string; children: React.ReactNode }) {
  return (
    <Link to={to} state={{ fromList: true }} className="item-todo">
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
              <Skeleton width={56} height={56} />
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
