import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import { changeItem, deleteItem, refreshItem, searchShops } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import type { Item, ItemsResponse, ItemSummary, Priority, SearchedShop } from '../api/types.ts'
import { useBusy } from '../lib/busy.ts'
import { chooseLabels } from '../lib/labelling.ts'
import { count, itemTitle, keepUnits, variantText } from '../lib/format.ts'
import { Empty, LoadError, Loading, ProductImage, Skeleton, StaleNote, Variant } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { ConfirmDialog } from '../ui/dialog.tsx'
import { Segmented, Stepper } from '../ui/field.tsx'
import { Icon } from '../ui/icons.tsx'
import { toast, toastError } from '../ui/toast.ts'
import { EditItemDialog, Notes } from './item-details.tsx'
import { LabelsButton } from './labels.tsx'
import { addAgain } from './added.ts'
import { Matches } from './item-matches.tsx'
import { Prices } from './item-prices.tsx'
import { VariantDialog } from './item-variants.tsx'
import { PriceHistory } from './price-chart.tsx'

export function ItemScreen() {
  const { id } = useParams()
  // Going from one item to another starts afresh, with its own notes and dialogs.
  return <ItemPage key={id} id={Number(id)} />
}

function ItemPage({ id }: { id: number }) {
  const key = `/items/${id}`
  const list = useData<ItemsResponse>('/items')
  // The refresh of one item is counted together with all others.
  const checking = list.data?.refresh.running ?? false
  const { data, error, at } = useData<Item>(key, {
    every: (item) => (checking || item.status === 'searching') && 2000,
  })
  const retry = () => void store.fetch(key)
  const summary: ItemSummary | undefined = data ?? list.data?.items.find((item) => item.id === id)
  const name = summary?.name
  const navigate = useNavigate()
  const { hash, state } = useLocation()
  const fromList = (state as { fromList?: boolean } | null)?.fromList === true
  // The list and the plan link straight to the choice.
  const [choosing, setChoosing] = useState(hash === '#variant')

  useEffect(() => {
    document.title = name ? `${name} – Shopcom` : 'Shopcom'
  }, [name])

  useEffect(() => {
    // Asked for once. A reload must not open it again.
    if (hash === '#variant') window.history.replaceState(window.history.state, '', window.location.pathname)
  }, [hash])

  if (error instanceof ApiError && error.code === 'not_found') {
    return (
      <Empty
        page
        title="This item isn't on the list"
        action={
          <Link className="button" data-look="primary" to="/">
            Go to the list
          </Link>
        }
      >
        It has been removed, or bought. What you bought is under History.
      </Empty>
    )
  }

  return (
    <article className="item-page">
      {/* Going back, rather than to a new list, keeps the place in it. */}
      <Link
        className="back"
        to="/"
        onClick={(event) => {
          if (!fromList || event.ctrlKey || event.metaKey || event.shiftKey) return
          event.preventDefault()
          void navigate(-1)
        }}
      >
        <Icon name="back" size={18} /> List
      </Link>
      {summary && <ItemHead item={summary} full={data} checking={checking} onChoose={() => setChoosing(true)} />}
      {data ? (
        <ItemBody
          item={data}
          note={<StaleNote error={error} at={at} retry={retry} />}
          onChoose={() => setChoosing(true)}
        />
      ) : error ? (
        <LoadError error={error} retry={retry} what="this item" />
      ) : (
        <ItemSkeleton head={!summary} />
      )}
      {choosing && data && data.variants.length > 0 && (
        <VariantDialog item={data} chosen={data.variant} onClose={() => setChoosing(false)} />
      )}
    </article>
  )
}

function ItemHead({
  item,
  full,
  checking,
  onChoose,
}: {
  item: ItemSummary
  full: Item | undefined
  checking: boolean
  onChoose: () => void
}) {
  const [refreshing, refresh] = useBusy()
  const [copying, copy] = useBusy()
  const [dialog, setDialog] = useState<'edit' | 'delete' | null>(null)
  const navigate = useNavigate()

  const change = (patch: Parameters<typeof changeItem>[1]) => void changeItem(item.id, patch).catch(toastError)
  const remove = async () => {
    setDialog(null)
    void navigate('/')
    try {
      await deleteItem(item.id)
      toast(`Removed ${itemTitle(item)}.`)
    } catch (error) {
      toastError(error)
    }
  }

  return (
    <header className="item-head">
      <ProductImage src={item.imageUrl} size="large" />
      <div className="item-head-text">
        <div className="item-head-name">
          <h1 tabIndex={-1}>{keepUnits(item.name)}</h1>
          {item.variant && (
            <div className="item-head-variant">
              <Variant of={item.variant} />
              {full && full.variants.length > 0 && (
                <Button look="quiet" size="small" onClick={onChoose}>
                  Change<span className="hidden"> the variant</span>
                </Button>
              )}
            </div>
          )}
        </div>
        <div className="item-head-labels">
          <LabelsButton
            project={item.project}
            buyer={item.buyer}
            name={item.name}
            onClick={() => chooseLabels(item.id)}
          />
        </div>
        {full && <Facts item={full} />}
        <div className="item-choices">
          <Segmented<Priority>
            label="When"
            value={item.priority}
            writes
            onChange={(priority) => change({ priority })}
            options={[
              { value: 'now', label: 'Buy now' },
              { value: 'later', label: 'Later' },
            ]}
          />
          <Stepper label="Quantity" value={item.quantity} onChange={(quantity) => change({ quantity })} />
          <div className="item-head-actions">
            <Button
              size="small"
              icon="refresh"
              busy={refreshing || checking}
              writes
              onClick={() => void refresh(() => refreshItem(item.id))}
            >
              Refresh prices
            </Button>
            <Button
              size="small"
              icon="edit"
              writes
              aria-disabled={!full || undefined}
              onClick={() => full && setDialog('edit')}
            >
              Edit
            </Button>
            <Button
              size="small"
              icon="copy"
              busy={copying}
              writes
              title="Adds the same product as a separate item, for another project or buyer"
              onClick={() => void copy(() => addAgain(item))}
            >
              Add again
            </Button>
            <Button size="small" icon="trash" writes onClick={() => setDialog('delete')}>
              Delete
            </Button>
          </div>
        </div>
      </div>
      {dialog === 'edit' && full && <EditItemDialog item={full} onClose={() => setDialog(null)} />}
      {dialog === 'delete' && (
        <ConfirmDialog
          title="Delete this item?"
          confirm="Delete"
          onConfirm={() => void remove()}
          onClose={() => setDialog(null)}
        >
          {item.variant ? `${item.name}, ${variantText(item.variant)},` : item.name} is removed from the list, with its prices, notes and price history. This can't be undone.
        </ConfirmDialog>
      )}
    </header>
  )
}

function Facts({ item }: { item: Item }) {
  const facts = [
    ['Brand', item.brand],
    ['Part number', item.mpn],
    ['Barcode', item.ean],
  ].filter(([, value]) => value)
  if (facts.length === 0) return null
  return (
    <dl className="facts">
      {facts.map(([label, value]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  )
}

function ItemBody({ item, note, onChoose }: { item: Item; note: React.ReactNode; onChoose: () => void }) {
  // The list and the plan link straight to what an item needs.
  const { hash } = useLocation()
  useEffect(() => {
    if (hash) document.getElementById(hash.slice(1))?.scrollIntoView({ block: 'start' })
  }, [hash])

  return (
    <div className="item-columns">
      <div className="item-main">
        {note}
        {item.status === 'needs_variant' && (
          <section className="needs">
            <div>
              <h2>Which one?</h2>
              <p>This product comes in {count(item.variants.length, 'variant')}, with their own prices.</p>
            </div>
            <Button look="primary" onClick={onChoose}>
              Choose a variant
            </Button>
          </section>
        )}
        <Matches item={item} />
        <Prices item={item} />
        <PriceHistory history={item.history} />
      </div>
      <aside className="item-aside" aria-label="About this item">
        <Notes item={item} />
        <SearchedShops item={item} />
      </aside>
    </div>
  )
}

const results: Record<SearchedShop['result'], string> = {
  found: 'Found',
  none: 'Not found',
  error: "Couldn't search",
  searching: 'Searching',
}

function SearchedShops({ item }: { item: Item }) {
  const [busy, run] = useBusy()
  if (item.group !== 'compare') return null
  const searching = item.searchedShops.some((shop) => shop.result === 'searching')
  return (
    <section className="aside-block">
      <h2>Searched shops</h2>
      {item.searchedShops.length > 0 ? (
        <ul className="searched" aria-live="polite">
          {item.searchedShops.map((shop) => (
            <li key={shop.shopId}>
              <span>{shop.shopName}</span>
              <span className="searched-result" data-result={shop.result}>
                {shop.result === 'searching' && <span className="pulse" />}
                {results[shop.result]}
              </span>
              {shop.message && <p>{shop.message}</p>}
            </li>
          ))}
        </ul>
      ) : (
        <p className="aside-text">No other shop has been searched yet.</p>
      )}
      <Button
        size="small"
        icon="search"
        busy={busy || searching}
        writes
        onClick={() => void run(() => searchShops(item.id))}
      >
        Search again
      </Button>
    </section>
  )
}

function ItemSkeleton({ head }: { head: boolean }) {
  return (
    <Loading label="the item">
      {head && (
        <div className="item-head">
          <Skeleton width="100%" height={160} />
          <div className="item-head-text">
            <Skeleton width="70%" height={28} />
            <Skeleton width="40%" />
          </div>
        </div>
      )}
      <div className="item-columns">
        <div className="item-main">
          <Skeleton width={90} height={20} />
          <div className="sheet">
            {[1, 2, 3].map((row) => (
              <div className="offer" key={row}>
                <div>
                  <Skeleton width={130} height={18} />
                  <Skeleton width={190} />
                </div>
                <Skeleton width={90} height={20} />
              </div>
            ))}
          </div>
        </div>
      </div>
    </Loading>
  )
}
