import { type FormEvent, useRef, useState } from 'react'
import { addOffer, changeOffer, deleteOffer } from '../api/actions.ts'
import { useData } from '../api/cache.ts'
import type { Item, Offer, OfferPatch, Settings, Shop, Stock } from '../api/types.ts'
import { useBusy } from '../lib/busy.ts'
import {
  formatAmount,
  formatDate,
  formatDkk,
  formatDkkShort,
  formatMoney,
  formatWhen,
  parseDkk,
  unitPriceAt,
} from '../lib/format.ts'
import { findLink, shopNameFrom } from '../lib/link.ts'
import { Note, Price, ShopLink, StockLabel } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { AmountInput, amountError, Field, Segmented, TextInput } from '../ui/field.tsx'
import { toast, toastError } from '../ui/toast.ts'
import { focusFirstError, shopFields, ShopNameInput } from './hand-form.tsx'

export function Prices({ item }: { item: Item }) {
  const [adding, setAdding] = useState(false)
  const { data: settings } = useData<Settings>('/settings')
  const shops = new Map(settings?.shops.map((shop) => [shop.id, shop]))
  const accepted = item.offers
    .filter((offer) => offer.state === 'accepted')
    .toSorted(
      (a, b) =>
        Number(b.id === item.best?.offerId) - Number(a.id === item.best?.offerId) ||
        Number(a.priceDkk === null) - Number(b.priceDkk === null) ||
        Number(a.stock === 'out_of_stock') - Number(b.stock === 'out_of_stock') ||
        (unitPriceAt(a, item.quantity) ?? 0) - (unitPriceAt(b, item.quantity) ?? 0),
    )
  const rejected = item.offers.filter((offer) => offer.state === 'rejected')
  const comparable = accepted.filter((offer) => offer.priceDkk !== null).length > 1

  return (
    <section id="prices" className="item-section">
      <header className="section-head">
        <h2>Prices</h2>
        <Button size="small" icon="plus" writes onClick={() => setAdding(true)}>
          Add a shop
        </Button>
      </header>
      {accepted.length === 0 ? (
        <p className="list-empty">No shop yet. Add one with a link, or type its price.</p>
      ) : (
        <ul className="sheet">
          {accepted.map((offer) => (
            <OfferRow
              key={offer.id}
              item={item}
              offer={offer}
              shop={shops.get(offer.shopId)}
              best={comparable && offer.id === item.best?.offerId && offer.stock !== 'out_of_stock'}
            />
          ))}
        </ul>
      )}
      {rejected.length > 0 && <Rejected itemId={item.id} offers={rejected} />}
      {adding && <AddShopDialog item={item} onClose={() => setAdding(false)} />}
    </section>
  )
}

function OfferRow({ item, offer, shop, best }: { item: Item; offer: Offer; shop: Shop | undefined; best: boolean }) {
  const [editing, setEditing] = useState(false)
  const needsVariant = item.status === 'needs_variant'
  const unit = unitPriceAt(offer, item.quantity)
  return (
    <li className="offer" data-out={offer.stock === 'out_of_stock' || undefined}>
      <div className="offer-shop">
        <h3>
          {offer.shopName}
          {best && <span className="best">Best price</span>}
        </h3>
        <p className="offer-facts">
          <StockLabel stock={offer.stock} delivery={offer.delivery} />
          <span>{shippingText(offer, shop)}</span>
        </p>
        <p className="offer-age">{ageText(offer)}</p>
        {listedText(offer) && <p className="offer-age">{listedText(offer)}</p>}
        {!offer.manual && offer.quantityPrices.length > 0 && <QuantityPrices offer={offer} quantity={item.quantity} />}
        {offer.error && <p className="offer-error">Last check failed. {offer.error}</p>}
      </div>
      <div className="offer-price">
        {unit === null ? (
          <p className="offer-none">{needsVariant ? 'Depends on the variant' : 'No price'}</p>
        ) : (
          <Price dkk={unit} />
        )}
        {unit !== offer.priceDkk && <p className="offer-original">each, for {item.quantity}</p>}
      </div>
      <div className="offer-actions">
        {offer.url && (
          <ShopLink href={offer.url} label={`Open at ${offer.shopName}`}>
            Open
          </ShopLink>
        )}
        <Button
          size="small"
          look={offer.priceDkk === null && !needsVariant ? 'primary' : 'secondary'}
          writes
          onClick={() => setEditing(true)}
        >
          {offer.priceDkk === null ? 'Enter price' : 'Edit'}
          <span className="hidden"> for {offer.shopName}</span>
        </Button>
      </div>
      {offer.foundPriceDkk !== null && offer.priceDkk !== null && (
        <FoundPrice itemId={item.id} offer={offer} found={offer.foundPriceDkk} mine={offer.priceDkk} />
      )}
      {editing && <OfferDialog itemId={item.id} offer={offer} shop={shop} onClose={() => setEditing(false)} />}
    </li>
  )
}

/** The shop's page says something else than what Marc typed. His price stands until he says so. */
function FoundPrice({ itemId, offer, found, mine }: { itemId: number; offer: Offer; found: number; mine: number }) {
  const [busy, run] = useBusy()
  const answer = (useFoundPrice: boolean) => void run(() => changeOffer(itemId, offer.id, { useFoundPrice }))
  return (
    <div className="offer-found">
      <Note kind="attention">
        <p>
          {offer.shopName} now shows <strong>{formatDkk(found)}</strong> You typed {formatDkk(mine)}
          {offer.priceAt && ` on ${formatDate(offer.priceAt)}`}.
        </p>
        <span className="offer-found-actions">
          <Button size="small" look="primary" busy={busy} writes onClick={() => answer(true)}>
            Use {formatDkkShort(found)}
          </Button>
          <Button size="small" writes onClick={() => answer(false)}>
            Keep mine
          </Button>
        </span>
      </Note>
    </div>
  )
}

/** The rule of the shop, or else what its page says. The same order as the buying plan uses. */
function shippingText(offer: Offer, shop: Shop | undefined): string {
  if (shop && shop.shippingFeeDkk !== null) {
    if (shop.shippingFeeDkk === 0) return 'Free shipping'
    const free = shop.freeShippingFromDkk
    return `Shipping ${formatDkkShort(shop.shippingFeeDkk)}${free === null ? '' : `, free from ${formatDkkShort(free)}`}`
  }
  if (offer.shippingDkk === 0) return 'Free shipping'
  if (offer.shippingDkk !== null) return `Shipping ${formatDkkShort(offer.shippingDkk)}`
  return 'Shipping unknown, counted as 50\u00a0kr.'
}

function ageText(offer: Offer): string {
  if (offer.manual && offer.priceAt) return `Price typed by you on ${formatDate(offer.priceAt)}`
  if (offer.priceDkk === null) return offer.checkedAt ? `Checked ${formatWhen(offer.checkedAt)}` : ''
  if (offer.estimate && offer.priceAt) return `Estimate: the price is from ${formatDate(offer.priceAt)}`
  return offer.checkedAt ? `Checked ${formatWhen(offer.checkedAt)}` : ''
}

/** What the shop's page says, when that is not the price shown here. */
function listedText({ original, vat, manual }: Offer): string {
  if (!original || manual) return ''
  const listed = `Listed ${formatMoney(original)}`
  if (vat === 'converted') return `${listed}, German VAT replaced by Danish`
  if (vat === 'added') return `${listed} without VAT, 25% added`
  return original.currency === 'DKK' ? '' : listed
}

function QuantityPrices({ offer, quantity }: { offer: Offer; quantity: number }) {
  const used = offer.quantityPrices.findLast((step) => step.from <= quantity)
  return (
    <ul className="quantity-prices" aria-label={`Quantity discounts at ${offer.shopName}`}>
      {offer.quantityPrices.map((step) => (
        <li key={step.from} data-used={step === used || undefined}>
          {step.from} or more: <strong>{formatDkk(step.priceDkk)}</strong> each
        </li>
      ))}
    </ul>
  )
}

function OfferDialog({
  itemId,
  offer,
  shop,
  onClose,
}: {
  itemId: number
  offer: Offer
  shop: Shop | undefined
  onClose: () => void
}) {
  const form = useRef<HTMLFormElement>(null)
  // Only what was changed here is sent, also when the shop's price changes meanwhile.
  const [before] = useState(offer)
  const [price, setPrice] = useState(before.priceDkk === null ? '' : formatAmount(before.priceDkk))
  const [shipping, setShipping] = useState(before.shippingDkk === null ? '' : formatAmount(before.shippingDkk))
  const [stock, setStock] = useState<Stock>(before.stock)
  const [errors, setErrors] = useState<{ price?: string; shipping?: string }>({})
  const [removing, setRemoving] = useState(false)
  const [busy, run] = useBusy()

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const priceDkk = parseDkk(price)
    const shippingDkk = parseDkk(shipping)
    const found: typeof errors = {}
    if (priceDkk === null && (price.trim() || before.priceDkk === null)) found.price = amountError
    if (shipping.trim() && shippingDkk === null) found.shipping = amountError
    setErrors(found)
    if (found.price || found.shipping) {
      focusFirstError(form.current)
      return
    }
    // Only what changed: sending the price makes it Marc's own.
    const change: OfferPatch = {}
    if (priceDkk !== null && priceDkk !== before.priceDkk) change.priceDkk = priceDkk
    if (shippingDkk !== before.shippingDkk) change.shippingDkk = shippingDkk
    if (stock !== before.stock) change.stock = stock
    if (Object.keys(change).length === 0 || (await run(() => changeOffer(itemId, offer.id, change)))) onClose()
  }

  const automatic = async () => {
    if (await run(() => changeOffer(itemId, offer.id, { automatic: true }))) onClose()
  }

  const reject = () => {
    onClose()
    changeOffer(itemId, offer.id, { state: 'rejected' }).then(
      () =>
        toast(`Left out ${offer.shopName}.`, {
          action: {
            label: 'Undo',
            run: () => void changeOffer(itemId, offer.id, { state: 'accepted' }).catch(toastError),
          },
        }),
      toastError,
    )
  }

  const remove = async () => {
    if (await run(() => deleteOffer(itemId, offer.id))) onClose()
  }

  return (
    <Dialog title={offer.shopName} onClose={onClose}>
      <form ref={form} className="form" onSubmit={(event) => void submit(event)} noValidate>
        <div className="dialog-text">
          <p>{offer.name}</p>
          {offer.matchReason && <p className="field-hint">{offer.matchReason}</p>}
        </div>
        <div className="form-row">
          <Field label="Price for one" error={errors.price} hint="With VAT">
            <AmountInput value={price} onChange={setPrice} />
          </Field>
          <Field
            label="Shipping"
            optional
            error={errors.shipping}
            hint={shop?.shippingFeeDkk != null ? "The shop's rule goes first" : undefined}
          >
            <AmountInput value={shipping} onChange={setShipping} />
          </Field>
        </div>
        <div className="field">
          <span className="field-title" aria-hidden="true">
            Stock
          </span>
          <Segmented<Stock>
            label="Stock"
            value={stock}
            onChange={setStock}
            options={[
              { value: 'in_stock', label: 'In stock' },
              { value: 'out_of_stock', label: 'Out' },
              { value: 'unknown', label: 'Unknown' },
            ]}
          />
        </div>
        {offer.manual ? (
          shop?.readsLinks &&
          offer.url && (
            <Note>
              <p>You typed this price, so it stays as it is.</p>
              <Button size="small" writes onClick={() => void automatic()}>
                Follow the shop's price
              </Button>
            </Note>
          )
        ) : (
          <p className="field-hint">
            A price you type is kept until you change it. Shopcom asks if the shop's differs.
          </p>
        )}
        <div className="form-actions">
          <Button type="submit" look="primary" busy={busy} writes>
            Save
          </Button>
          <Button look="quiet" onClick={onClose}>
            Cancel
          </Button>
        </div>
      </form>
      <div className="dialog-danger">
        {removing ? (
          <>
            <p>Remove {offer.shopName} and its price from this item?</p>
            <Button look="danger" size="small" writes onClick={() => void remove()}>
              Remove
            </Button>
            <Button look="quiet" size="small" onClick={() => setRemoving(false)}>
              Keep it
            </Button>
          </>
        ) : (
          <>
            <Button look="quiet" size="small" writes onClick={reject}>
              It's another product
            </Button>
            <Button look="quiet" size="small" icon="trash" writes onClick={() => setRemoving(true)}>
              Remove this shop
            </Button>
          </>
        )}
      </div>
    </Dialog>
  )
}

function AddShopDialog({ item, onClose }: { item: Item; onClose: () => void }) {
  const settings = useData<Settings>('/settings')
  const form = useRef<HTMLFormElement>(null)
  const [how, setHow] = useState<'link' | 'hand'>('link')
  const [url, setUrl] = useState('')
  const [shopName, setShopName] = useState('')
  const [price, setPrice] = useState('')
  const [shipping, setShipping] = useState('')
  const [errors, setErrors] = useState<{ url?: string; shop?: string; price?: string; shipping?: string }>({})
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const link = findLink(url)
    const priceDkk = parseDkk(price)
    const shippingDkk = parseDkk(shipping)
    const found: typeof errors = {}
    if (!link && (how === 'link' || url.trim()))
      found.url = "That isn't a link. Copy the address of the product's page."
    if (how === 'hand') {
      if (!shopName.trim()) found.shop = 'Which shop is it?'
      if (priceDkk === null) found.price = amountError
      if (shipping.trim() && shippingDkk === null) found.shipping = amountError
    }
    setErrors(found)
    if (Object.keys(found).length > 0) {
      focusFirstError(form.current)
      return
    }
    setBusy(true)
    setFailure(null)
    try {
      await addOffer(
        item.id,
        how === 'link' && link
          ? { url: link }
          : {
              ...shopFields(shopName, settings.data?.shops ?? []),
              priceDkk: priceDkk ?? 0,
              ...(link ? { url: link } : {}),
              ...(shippingDkk === null ? {} : { shippingDkk }),
            },
      )
      onClose()
    } catch (error) {
      setBusy(false)
      setFailure((error as Error).message)
      if (how === 'link' && link) setShopName((old) => old || shopNameFrom(link))
    }
  }

  return (
    <Dialog title="Add a shop" onClose={onClose}>
      <form ref={form} className="form" onSubmit={(event) => void submit(event)} noValidate>
        <Segmented
          label="How"
          value={how}
          onChange={(next) => {
            setHow(next)
            setErrors({})
            setFailure(null)
          }}
          options={[
            { value: 'link', label: 'With a link' },
            { value: 'hand', label: 'By hand' },
          ]}
        />
        {how === 'hand' && (
          <>
            <Field label="Shop" error={errors.shop}>
              <ShopNameInput value={shopName} onChange={setShopName} />
            </Field>
            <div className="form-row">
              <Field label="Price for one" error={errors.price} hint="With VAT">
                <AmountInput value={price} onChange={setPrice} />
              </Field>
              <Field label="Shipping" optional error={errors.shipping}>
                <AmountInput value={shipping} onChange={setShipping} />
              </Field>
            </div>
          </>
        )}
        <Field
          label="Link to the product"
          optional={how === 'hand'}
          error={errors.url}
          hint={how === 'link' ? 'Shopcom reads the price from this page.' : undefined}
        >
          <TextInput
            value={url}
            onChange={setUrl}
            inputMode="url"
            autoCapitalize="none"
            autoComplete="off"
            spellCheck={false}
          />
        </Field>
        {failure && (
          <div role="alert">
            <Note kind="bad">
              <p>{failure}</p>
              {how === 'link' && (
                <Button
                  size="small"
                  onClick={() => {
                    setHow('hand')
                    setFailure(null)
                  }}
                >
                  Type the price
                </Button>
              )}
            </Note>
          </div>
        )}
        <div className="form-actions">
          <Button type="submit" look="primary" busy={busy} writes>
            Add shop
          </Button>
          <Button look="quiet" onClick={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

function Rejected({ itemId, offers }: { itemId: number; offers: Offer[] }) {
  return (
    <details className="more">
      <summary>Not the same product ({offers.length})</summary>
      <ul className="rejected">
        {offers.map((offer) => (
          <li key={offer.id}>
            <div>
              <p>{offer.name}</p>
              <p className="offer-age">{offer.shopName}</p>
            </div>
            <Button
              size="small"
              writes
              onClick={() => void changeOffer(itemId, offer.id, { state: 'accepted' }).catch(toastError)}
            >
              It is the same<span className="hidden">: {offer.name}</span>
            </Button>
          </li>
        ))}
      </ul>
    </details>
  )
}
