import { type FormEvent, useId, useRef, useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { changeItem, refreshAll, refreshItem } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import type { Item, ItemsResponse, ItemSummary, Refresh } from '../api/types.ts'
import { type Adding, addLink, dismissAdding, useAdding } from '../lib/adding.ts'
import { useConnection } from '../lib/connection.ts'
import { keepFocus } from '../lib/focus.ts'
import { count, formatDkk, formatWhen, itemTitle, keepUnits } from '../lib/format.ts'
import { chooseLabels } from '../lib/labelling.ts'
import { useLabelFilter } from '../lib/filter.ts'
import { byProject, inProject, isFiltering, type LabelFilter, noFilter, ofBuyer, subtotal } from '../lib/labels.ts'
import { findLink, hostOf } from '../lib/link.ts'
import { matchesSearch } from '../lib/variants.ts'
import { Empty, LoadError, Loading, PageHead, Price, ProductImage, Skeleton, StaleNote, Variant } from '../ui/bits.tsx'
import { Button, IconButton } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { Stepper, TextInput } from '../ui/field.tsx'
import { Icon } from '../ui/icons.tsx'
import { Menu } from '../ui/menu.tsx'
import { toast, toastError } from '../ui/toast.ts'
import { addAgain, toastAdded } from './added.ts'
import { DeleteItemDialog } from './delete-item.tsx'
import { HandForm } from './hand-form.tsx'
import { EditItemDialog } from './item-details.tsx'
import { CompanyMark, FilterFields, LabelsButton } from './labels.tsx'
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
  const grouped = items.some((item) => item.project)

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
        <Section title="Buy now" items={now} grouped={grouped} empty="Nothing to buy right now. Move something up from Later." />
      )}
      {(!searching || later.length > 0) && (
        <Section title="Later" items={later} grouped={grouped} empty="Things you need, but not yet. They stay out of the buying plan." />
      )}
    </>
  )
}

function Section({
  title,
  items,
  grouped,
  empty,
}: {
  title: string
  items: ItemSummary[]
  grouped: boolean
  empty: string
}) {
  return (
    <section className="list-section">
      <header className="list-head">
        <h2>
          {title} <span className="count">{items.length}</span>
        </h2>
        {items.length > 0 && <Subtotal items={items} label="Before shipping" />}
      </header>
      {items.length === 0 ? (
        <p className="list-empty">{empty}</p>
      ) : grouped ? (
        <div className="list-groups">
          {byProject(items).map((group) => (
            <ProjectGroup key={group.project?.id ?? 'none'} name={group.project?.name ?? null} items={group.items} />
          ))}
        </div>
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

function ProjectGroup({ name, items }: { name: string | null; items: ItemSummary[] }) {
  const title = useId()
  return (
    <div className="sheet list-group">
      <header className="list-group-head">
        <h3 id={title}>
          {name ?? 'No project'} <span className="count">{items.length}</span>
        </h3>
        <Subtotal items={items} label="Subtotal" />
      </header>
      <ul aria-labelledby={title}>
        {items.map((item) => (
          <ItemRow key={item.id} item={item} />
        ))}
      </ul>
    </div>
  )
}

function Subtotal({ items, label }: { items: ItemSummary[]; label: string }) {
  const { dkk, unpriced } = subtotal(items)
  return (
    <p className="subtotal">
      {unpriced < items.length && (
        <span>
          {label} <Price dkk={dkk} />
        </span>
      )}
      {unpriced > 0 && <span>{unpriced} without a price</span>}
    </p>
  )
}

/** The name of the item after this one, or before it, wherever that is on the page. */
function nameInNextRow(row: HTMLElement | null): HTMLElement | null {
  const rows = [...document.querySelectorAll('.item-row')]
  const at = row ? rows.indexOf(row) : -1
  const other = at < 0 ? undefined : (rows[at + 1] ?? rows[at - 1])
  return other?.querySelector<HTMLElement>('.item-name') ?? null
}

function ItemRow({ item }: { item: ItemSummary }) {
  const { id, name, best, quantity, priority } = item
  const row = useRef<HTMLLIElement>(null)
  const [counting, setCounting] = useState(false)
  const [dialog, setDialog] = useState<'edit' | 'delete' | null>(null)
  const stepper = useId()
  const change = (patch: Parameters<typeof changeItem>[1]) => changeItem(id, patch)
  const page = { to: `/items/${id}`, state: { fromList: true } }
  const other = priority === 'now' ? 'Later' : 'Buy now'

  const move = async (button: HTMLElement) => {
    // Going on with the same button makes it quick to move several.
    const next = nameInNextRow(row.current)?.closest('.item-row')
    keepFocus(next?.querySelector(button.matches('.item-move') ? '.item-move' : '.item-more button'))
    try {
      await change({ priority: priority === 'now' ? 'later' : 'now' })
      toast(`Moved ${itemTitle(item)} to ${other}.`, {
        action: { label: 'Undo', run: () => void change({ priority }).catch(toastError) },
      })
    } catch (error) {
      toastError(error)
    }
  }
  const refresh = async () => {
    try {
      await refreshItem(id)
    } catch (error) {
      toastError(error)
    }
  }
  const moveIcon = priority === 'now' ? 'lower' : 'raise'

  return (
    <li className="item-row" ref={row} data-item={id}>
      <Link {...page} tabIndex={-1} aria-hidden="true" className="item-image">
        <ProductImage src={item.imageUrl} size="row" />
      </Link>
      <div className="item-text">
        <Link {...page} className="item-name">
          {keepUnits(name)}
        </Link>
        <Variant of={item.variant} />
        {/* The project of the others is the heading above them. */}
        {item.project ? (
          item.buyer === 'company' && (
            <p className="labels">
              <CompanyMark buyer={item.buyer} />
            </p>
          )
        ) : (
          <LabelsButton project={null} buyer={item.buyer} name={name} onClick={() => chooseLabels(id)} />
        )}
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
      {/* The menu has all actions. Those used most stand beside it where there is room. */}
      <div className="item-actions">
        <IconButton
          icon={moveIcon}
          className="item-move"
          label={`Move to ${other}: ${name}`}
          title={`Move to ${other}`}
          writes
          onClick={(event) => void move(event.currentTarget)}
        />
        <IconButton
          icon="project"
          className="item-wide"
          label={`Project and buyer of ${name}`}
          title="Project and buyer"
          onClick={() => chooseLabels(id)}
        />
        <IconButton
          icon="trash"
          className="item-wide"
          label={`Delete ${name}`}
          title="Delete"
          writes
          onClick={() => setDialog('delete')}
        />
        <Menu
          className="item-more"
          label={`More for ${name}`}
          actions={[
            { label: `Move to ${other}`, icon: moveIcon, run: (button) => void move(button) },
            { label: 'Project and buyer', icon: 'project', run: () => chooseLabels(id) },
            { label: 'Edit details', icon: 'edit', run: () => setDialog('edit') },
            { label: 'Refresh prices', icon: 'refresh', run: () => void refresh() },
            { label: 'Add again', icon: 'copy', run: () => void addAgain(item) },
            { label: 'Delete', icon: 'trash', danger: true, run: () => setDialog('delete') },
          ]}
        />
      </div>
      {dialog === 'edit' && <EditDialog id={id} onClose={() => setDialog(null)} />}
      {dialog === 'delete' && (
        <DeleteItemDialog
          item={item}
          onDelete={() => keepFocus(nameInNextRow(row.current))}
          onClose={() => setDialog(null)}
        />
      )}
    </li>
  )
}

/** The list does not have every detail of an item, so those are asked for first. */
function EditDialog({ id, onClose }: { id: number; onClose: () => void }) {
  const key = `/items/${id}`
  const { data, error } = useData<Item>(key)
  if (data) return <EditItemDialog item={data} onClose={onClose} />
  return (
    <Dialog title="Edit details" onClose={onClose}>
      {error ? (
        <LoadError error={error} retry={() => void store.fetch(key)} what="this item" />
      ) : (
        <Loading label="the item">
          <Skeleton width="100%" height={180} />
        </Loading>
      )}
    </Dialog>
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
