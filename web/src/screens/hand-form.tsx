import { type FormEvent, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { addItem } from '../api/actions.ts'
import { useData } from '../api/cache.ts'
import type { NewItem, Priority, Settings, Shop } from '../api/types.ts'
import { dismissAdding, useAdding } from '../lib/adding.ts'
import { parseDkk, shorten } from '../lib/format.ts'
import { findLink, hostOf, productNameFrom, shopNameFrom } from '../lib/link.ts'
import { Note } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { AmountInput, amountError, Field, Segmented, Stepper, TextInput, useFieldProps } from '../ui/field.tsx'
import { toast } from '../ui/toast.ts'

/** Focuses the first field with an error, after it is on screen. */
// oxlint-disable-next-line react/only-export-components
export function focusFirstError(form: HTMLFormElement | null) {
  requestAnimationFrame(() => form?.querySelector<HTMLElement>('[aria-invalid]')?.focus())
}

/** The shop as the API wants it: a known one by its id, any other by its name. */
// oxlint-disable-next-line react/only-export-components
export function shopFields(name: string, shops: Shop[]): { shopId: string } | { shopName: string } {
  const typed = name.trim()
  const known = shops.find((shop) => shop.name.toLowerCase() === typed.toLowerCase())
  return known ? { shopId: known.id } : { shopName: typed }
}

export function ShopNameInput({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const { data } = useData<Settings>('/settings')
  const { id } = useFieldProps()
  return (
    <>
      <TextInput value={value} onChange={onChange} list={`${id}-shops`} autoComplete="off" />
      <datalist id={`${id}-shops`}>
        {data?.shops.map((shop) => (
          <option key={shop.id} value={shop.name} />
        ))}
      </datalist>
    </>
  )
}

/** Any item from any shop. Starts with what the link gives away when a shop refused to be read. */
export function HandForm({ url = '', onClose }: { url?: string; onClose: () => void }) {
  const navigate = useNavigate()
  const settings = useData<Settings>('/settings')
  const failed = useAdding().find((adding) => adding.url === url)
  const form = useRef<HTMLFormElement>(null)
  const [values, setValues] = useState({
    name: url ? productNameFrom(url) : '',
    shop: url ? shopNameFrom(url) : '',
    price: '',
    shipping: '',
    url,
    brand: '',
    mpn: '',
    ean: '',
  })
  const [quantity, setQuantity] = useState(1)
  const [priority, setPriority] = useState<Priority>('now')
  const [errors, setErrors] = useState<Partial<Record<keyof typeof values, string>>>({})
  const [failure, setFailure] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const bind = (key: keyof typeof values) => ({
    value: values[key],
    onChange: (value: string) => {
      setValues((old) => ({ ...old, [key]: value }))
      setErrors((old) => ({ ...old, [key]: undefined }))
    },
  })

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const price = parseDkk(values.price)
    const shipping = parseDkk(values.shipping)
    const link = findLink(values.url)
    const found: typeof errors = {}
    if (!values.name.trim()) found.name = 'Give it a name.'
    if (!values.shop.trim()) found.shop = 'Which shop sells it?'
    if (values.price.trim() && price === null) found.price = amountError
    if (values.shipping.trim() && shipping === null) found.shipping = amountError
    if (values.url.trim() && !link) found.url = "That isn't a link."
    setErrors(found)
    if (Object.keys(found).length > 0) {
      focusFirstError(form.current)
      return
    }

    const body: NewItem = {
      name: values.name.trim(),
      ...shopFields(values.shop, settings.data?.shops ?? []),
      quantity,
      priority,
    }
    if (price !== null) body.priceDkk = price
    if (shipping !== null) body.shippingDkk = shipping
    if (link) body.url = link
    for (const key of ['brand', 'mpn', 'ean'] as const) if (values[key].trim()) body[key] = values[key].trim()

    setBusy(true)
    setFailure(null)
    try {
      const { item, existed } = await addItem(body)
      if (failed) dismissAdding(failed.id)
      onClose()
      toast(existed ? `${shorten(item.name)} is already on your list.` : `Added ${shorten(item.name)}.`, {
        action: { label: 'Open', run: () => void navigate(`/items/${item.id}`) },
      })
    } catch (error) {
      setBusy(false)
      setFailure((error as Error).message)
    }
  }

  return (
    <Dialog title="Add by hand" onClose={onClose}>
      <form ref={form} className="form" onSubmit={(event) => void submit(event)} noValidate>
        {failed?.error && (
          <Note>
            <p>{hostOf(url)} couldn't be read, so check the name and type the price from its page.</p>
          </Note>
        )}
        <Field label="Product" error={errors.name}>
          <TextInput {...bind('name')} autoComplete="off" />
        </Field>
        <Field label="Shop" error={errors.shop}>
          <ShopNameInput {...bind('shop')} />
        </Field>
        <div className="form-row">
          <Field label="Price for one" optional error={errors.price} hint="With VAT">
            <AmountInput {...bind('price')} />
          </Field>
          <Field label="Shipping" optional error={errors.shipping}>
            <AmountInput {...bind('shipping')} />
          </Field>
        </div>
        <Field label="Link" optional error={errors.url}>
          <TextInput {...bind('url')} inputMode="url" autoCapitalize="none" autoComplete="off" spellCheck={false} />
        </Field>
        <div className="form-choices">
          <Stepper label="Quantity" value={quantity} onChange={setQuantity} />
          <Segmented
            label="When"
            value={priority}
            onChange={setPriority}
            options={[
              { value: 'now', label: 'Buy now' },
              { value: 'later', label: 'Later' },
            ]}
          />
        </div>
        <details className="more">
          <summary>Brand, part number and barcode</summary>
          <p className="field-hint">These let Shopcom find the same product at other shops.</p>
          <div className="form">
            <div className="form-row">
              <Field label="Brand">
                <TextInput {...bind('brand')} autoComplete="off" />
              </Field>
              <Field label="Part number (MPN)">
                <TextInput {...bind('mpn')} autoComplete="off" autoCapitalize="characters" spellCheck={false} />
              </Field>
            </div>
            <Field label="Barcode (EAN)">
              <TextInput {...bind('ean')} inputMode="numeric" autoComplete="off" />
            </Field>
          </div>
        </details>
        {failure && (
          <div role="alert">
            <Note kind="bad">
              <p>{failure}</p>
            </Note>
          </div>
        )}
        <div className="form-actions">
          <Button type="submit" look="primary" busy={busy} writes>
            Add to list
          </Button>
          <Button look="quiet" onClick={onClose}>
            Cancel
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
