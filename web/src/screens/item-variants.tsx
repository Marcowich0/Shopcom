import { useState } from 'react'
import { chooseVariant } from '../api/actions.ts'
import type { Item } from '../api/types.ts'
import { useBusy } from '../lib/busy.ts'
import { count, formatDkk } from '../lib/format.ts'
import { matchesSearch, readVariants, shortTitle } from '../lib/variants.ts'
import { ProductImage } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { Segmented } from '../ui/field.tsx'
import { Icon } from '../ui/icons.tsx'

/** One of possibly many variants: search by name, narrow by its few-valued choices, tap to choose. */
export function VariantDialog({ item, chosen, onClose }: { item: Item; chosen: string | null; onClose: () => void }) {
  const [search, setSearch] = useState('')
  const [wanted, setWanted] = useState<Record<number, string>>({})
  const [busyId, setBusyId] = useState<string | null>(null)
  const [busy, run] = useBusy()
  const { named, facets } = readVariants(item.variants)
  const shown = named.filter(
    (variant) =>
      matchesSearch(variant.name, search) &&
      facets.every(({ index }) => !wanted[index] || variant.parts[index] === wanted[index]),
  )

  const choose = async (id: string) => {
    setBusyId(id)
    if (await run(() => chooseVariant(item.id, id))) onClose()
  }

  return (
    <Dialog title="Choose a variant" onClose={onClose} wide>
      <div className="variant-filters">
        {named.length > 8 && (
          <div className="search-field">
            <Icon name="search" size={18} />
            <input
              type="search"
              className="input"
              aria-label="Search variants"
              placeholder="Search colour, number, size"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
          </div>
        )}
        {facets.map(({ index, values }) => (
          <Segmented
            key={index}
            label="Kind"
            value={wanted[index] ?? ''}
            onChange={(value) => setWanted((old) => ({ ...old, [index]: value }))}
            options={[{ value: '', label: 'All' }, ...values.map((value) => ({ value, label: value }))]}
          />
        ))}
      </div>
      <p className="variant-count" role="status">
        {shown.length === named.length ? count(named.length, 'variant') : `${shown.length} of ${named.length} variants`}
      </p>
      {shown.length === 0 ? (
        <div className="variant-none">
          <p>No variant matches.</p>
          <Button
            size="small"
            onClick={() => {
              setSearch('')
              setWanted({})
            }}
          >
            Show all
          </Button>
        </div>
      ) : (
        <ul className="variants">
          {shown.map((variant) => (
            <li key={variant.id}>
              <Button
                look="quiet"
                className="variant"
                writes
                busy={busy && busyId === variant.id}
                aria-current={chosen === variant.name || undefined}
                onClick={() => void choose(variant.id)}
              >
                <ProductImage src={variant.imageUrl} size="small" />
                <span className="variant-name">{shortTitle(variant, facets, wanted)}</span>
                <span className="variant-price">
                  {variant.priceDkk !== null && formatDkk(variant.priceDkk)}
                  {variant.stock === 'out_of_stock' && <span className="variant-out">Out of stock</span>}
                </span>
                {chosen === variant.name && <Icon name="check" />}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Dialog>
  )
}
