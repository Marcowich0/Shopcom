import { type FormEvent, type ReactNode, useRef, useState } from 'react'
import { changePassword, refreshAll, saveKey, saveShippingRule, signOut } from '../api/actions.ts'
import { signedOut, store, useData } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import type { ItemsResponse, Settings, Shop } from '../api/types.ts'
import { clearAdding } from '../lib/adding.ts'
import { useBusy } from '../lib/busy.ts'
import { formatAmount, formatDate, formatDkkShort, formatWhen, parseDkk, sentence } from '../lib/format.ts'
import { setTheme, type ThemeChoice, useThemeChoice } from '../lib/theme.ts'
import { LoadError, Loading, PageHead, Skeleton, StaleNote } from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { AmountInput, amountError, Field, Segmented, TextInput } from '../ui/field.tsx'
import { toast, toastError } from '../ui/toast.ts'
import { focusFirstError } from './hand-form.tsx'
import { PhoneHelp } from './phone-help.tsx'

export function SettingsScreen() {
  const { data, error, at } = useData<Settings>('/settings')
  const retry = () => void store.fetch('/settings')
  return (
    <div className="settings">
      <PageHead title="Settings" />
      <StaleNote error={data ? error : null} at={at} retry={retry} />
      {data ? (
        <>
          <Block
            title="Shops"
            text={
              <>
                Shopcom counts shipping by these rules. Change one if the shop has changed its price. Without a rule, it
                uses what the product's page says, or else 50&nbsp;kr. an order.
              </>
            }
          >
            <ul className="sheet">
              {data.shops.map((shop) => (
                <ShopRow key={shop.id} shop={shop} />
              ))}
            </ul>
          </Block>
          <PricesBlock ratesDate={data.rates.date} />
          <FarnellBlock farnell={data.keys.farnell} />
        </>
      ) : error ? (
        <LoadError error={error} retry={retry} what="the settings" />
      ) : (
        <SettingsSkeleton />
      )}
      <AppearanceBlock />
      <Block title="On your phone" text="Install Shopcom, and add products from the share menu of any app.">
        <PhoneHelp />
      </Block>
      <PasswordBlock />
      <SignOutBlock version={data?.version ?? null} />
    </div>
  )
}

function Block({ title, text, children }: { title: string; text?: ReactNode; children: ReactNode }) {
  return (
    <section className="settings-block">
      <div className="settings-label">
        <h2>{title}</h2>
        {text && <p>{text}</p>}
      </div>
      <div className="settings-content">{children}</div>
    </section>
  )
}

// --- Shops ---

function ShopRow({ shop }: { shop: Shop }) {
  const [editing, setEditing] = useState(false)
  return (
    <li className="shop">
      <div>
        <h3>{shop.name}</h3>
        <p className="shop-can">{whatItCan(shop)}</p>
        {shop.lastError && (
          <p className="offer-error">
            {sentence(shop.lastError)}
            {shop.retryAt && ` ${sentence(`Next try ${formatWhen(shop.retryAt)}`)}`}
          </p>
        )}
      </div>
      <p className="shop-rule">{ruleText(shop)}</p>
      <Button size="small" writes onClick={() => setEditing(true)}>
        Edit<span className="hidden"> shipping for {shop.name}</span>
      </Button>
      {editing && <RuleDialog shop={shop} onClose={() => setEditing(false)} />}
    </li>
  )
}

function whatItCan(shop: Shop): string {
  if (shop.needsKey && !shop.hasKey) return 'Needs an API key, see below'
  if (shop.group !== 'compare')
    return shop.readsLinks ? 'Reads links, planned on its own' : 'Price by hand, planned on its own'
  if (shop.searches) return shop.readsLinks ? 'Reads links and is searched' : 'Is searched'
  return shop.readsLinks ? 'Reads links' : 'Price by hand'
}

function ruleText(shop: Shop): ReactNode {
  if (shop.shippingFeeDkk === null) return <span className="shop-can">No rule: from the page, or else 50&nbsp;kr.</span>
  return (
    <>
      {shop.shippingFeeDkk === 0 ? 'Free shipping' : `${formatDkkShort(shop.shippingFeeDkk)} shipping`}
      {shop.freeShippingFromDkk !== null && (
        <span className="shop-can">Free from {formatDkkShort(shop.freeShippingFromDkk)}</span>
      )}
      {shop.shippingRuleSource === 'user' && <span className="shop-can">Set by you</span>}
    </>
  )
}

function RuleDialog({ shop, onClose }: { shop: Shop; onClose: () => void }) {
  const form = useRef<HTMLFormElement>(null)
  const show = (ore: number | null) => (ore === null ? '' : formatAmount(ore))
  const [fee, setFee] = useState(show(shop.shippingFeeDkk))
  const [free, setFree] = useState(show(shop.freeShippingFromDkk))
  const [errors, setErrors] = useState<{ fee?: string; free?: string }>({})
  const [busy, run] = useBusy()

  const save = async (rule: { shippingFeeDkk: number | null; freeShippingFromDkk: number | null }) => {
    if (await run(() => saveShippingRule(shop.id, rule))) {
      onClose()
      toast(`Saved the shipping for ${shop.name}.`)
    }
  }
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const shippingFeeDkk = parseDkk(fee)
    const freeShippingFromDkk = free.trim() ? parseDkk(free) : null
    const found: typeof errors = {}
    if (shippingFeeDkk === null) found.fee = amountError
    if (free.trim() && freeShippingFromDkk === null) found.free = amountError
    setErrors(found)
    if (found.fee || found.free) focusFirstError(form.current)
    else void save({ shippingFeeDkk, freeShippingFromDkk })
  }

  return (
    <Dialog title={`Shipping from ${shop.name}`} onClose={onClose}>
      <form ref={form} className="form" onSubmit={submit} noValidate>
        <div className="form-row">
          <Field label="One order costs" error={errors.fee} hint="Home delivery, with VAT">
            <AmountInput value={fee} onChange={setFee} />
          </Field>
          <Field label="Free from" optional error={errors.free} hint="Leave empty if never">
            <AmountInput value={free} onChange={setFree} />
          </Field>
        </div>
        <div className="form-actions">
          <Button type="submit" look="primary" busy={busy} writes>
            Save
          </Button>
          {shop.shippingFeeDkk !== null && (
            <Button look="quiet" writes onClick={() => void save({ shippingFeeDkk: null, freeShippingFromDkk: null })}>
              {shop.shippingRuleSource === 'user' ? 'Remove your rule' : 'Remove the rule'}
            </Button>
          )}
        </div>
      </form>
    </Dialog>
  )
}

// --- Prices ---

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

function PricesBlock({ ratesDate }: { ratesDate: string | null }) {
  const { data } = useData<ItemsResponse>('/items')
  const [busy, run] = useBusy()
  const refresh = data?.refresh
  return (
    <Block title="Prices" text="Checked once a day, slowly, so the shops aren't bothered.">
      <dl className="settings-facts">
        <div>
          <dt>Last checked</dt>
          <dd>
            <span role="status">
              {refresh?.running
                ? `Checking now, ${refresh.done} of ${refresh.total}`
                : refresh?.lastAt
                  ? capital(formatWhen(refresh.lastAt))
                  : 'When each was added'}
            </span>
          </dd>
        </div>
        <div>
          <dt>Exchange rates</dt>
          <dd>{ratesDate ? `From ${formatDate(ratesDate)}` : 'Not fetched yet'}</dd>
        </div>
      </dl>
      <Button size="small" icon="refresh" busy={busy || refresh?.running} writes onClick={() => void run(refreshAll)}>
        Check all prices now
      </Button>
    </Block>
  )
}

// --- Farnell ---

function FarnellBlock({ farnell }: { farnell: Settings['keys']['farnell'] }) {
  const [value, setValue] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, run] = useBusy()

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!value.trim()) {
      setError('Paste the key first.')
      return
    }
    if (await run(() => saveKey('farnell', value.trim()))) {
      setValue('')
      toast('Saved the Farnell key.')
    }
  }
  const remove = async () => {
    if (await run(() => saveKey('farnell', null))) toast('Removed the Farnell key.')
  }

  return (
    <Block
      title="Farnell key"
      text="Optional. Farnell only answers apps that have a key for its product search API. Without one, a Farnell link still gives the brand and part number."
    >
      {farnell.set && (
        <div className="key-set">
          <p>A key is set{farnell.hint && <span className="key-hint"> {farnell.hint}</span>}</p>
          <Button size="small" writes onClick={() => void remove()}>
            Remove
          </Button>
        </div>
      )}
      <form className="inline-form" onSubmit={(event) => void submit(event)} noValidate>
        <Field
          label={farnell.set ? 'Replace it with' : 'API key'}
          error={error}
          hint="Stored on the server and never shown again."
        >
          <TextInput
            type="password"
            autoComplete="off"
            value={value}
            onChange={(next) => {
              setValue(next)
              setError(null)
            }}
          />
        </Field>
        <Button type="submit" busy={busy} writes>
          Save
        </Button>
      </form>
    </Block>
  )
}

// --- This device ---

function AppearanceBlock() {
  const choice = useThemeChoice()
  return (
    <Block title="Appearance" text="Only on this device.">
      <Segmented<ThemeChoice>
        label="Appearance"
        value={choice}
        onChange={setTheme}
        options={[
          { value: 'system', label: 'As the device' },
          { value: 'light', label: 'Light' },
          { value: 'dark', label: 'Dark' },
        ]}
      />
    </Block>
  )
}

const shortest = 12

function PasswordBlock() {
  const empty = { current: '', next: '', again: '' }
  const form = useRef<HTMLFormElement>(null)
  const [values, setValues] = useState(empty)
  const [errors, setErrors] = useState<Partial<typeof empty>>({})
  const [busy, setBusy] = useState(false)
  const bind = (key: keyof typeof empty) => ({
    type: 'password',
    value: values[key],
    onChange: (value: string) => {
      setValues((old) => ({ ...old, [key]: value }))
      setErrors((old) => ({ ...old, [key]: undefined }))
    },
  })

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const found: typeof errors = {}
    if (!values.current) found.current = 'Type your current password.'
    if (values.next.length < shortest) found.next = `Use at least ${shortest} characters.`
    else if (values.again !== values.next) found.again = "The two don't match."
    setErrors(found)
    if (Object.keys(found).length > 0) {
      focusFirstError(form.current)
      return
    }
    setBusy(true)
    try {
      await changePassword(values.current, values.next)
      setValues(empty)
      toast('Password changed. Other devices have been signed out.')
    } catch (error) {
      if (error instanceof ApiError && error.code === 'unauthorized') {
        setErrors({ current: error.message })
        focusFirstError(form.current)
      } else if (error instanceof ApiError && error.code === 'invalid') setErrors({ next: error.message })
      else toastError(error)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Block title="Password" text="Changing it signs out every other device.">
      <form ref={form} className="form password-form" onSubmit={(event) => void submit(event)} noValidate>
        <input
          className="hidden"
          type="text"
          name="username"
          autoComplete="username"
          value="shopcom"
          readOnly
          tabIndex={-1}
          aria-hidden="true"
        />
        <Field label="Current password" error={errors.current}>
          <TextInput {...bind('current')} autoComplete="current-password" />
        </Field>
        <Field
          label="New password"
          error={errors.next}
          hint={`At least ${shortest} characters. A few random words work well.`}
        >
          <TextInput {...bind('next')} autoComplete="new-password" />
        </Field>
        <Field label="New password again" error={errors.again}>
          <TextInput {...bind('again')} autoComplete="new-password" />
        </Field>
        <div>
          <Button type="submit" busy={busy} writes>
            Change password
          </Button>
        </div>
      </form>
    </Block>
  )
}

function SignOutBlock({ version }: { version: string | null }) {
  const [busy, run] = useBusy()
  const leave = async () => {
    const done = await run(signOut)
    if (!done) return
    clearAdding()
    signedOut('out')
  }
  return (
    <Block title="This device" text="Signing out also removes what is kept here for reading offline.">
      <Button busy={busy} writes onClick={() => void leave()}>
        Sign out
      </Button>
      {version && <p className="version">Shopcom {version}</p>}
    </Block>
  )
}

function SettingsSkeleton() {
  return (
    <Loading label="the settings">
      <div className="settings-block">
        <div className="settings-label">
          <Skeleton width={80} height={20} />
        </div>
        <div className="settings-content">
          <div className="sheet">
            {[1, 2, 3, 4].map((row) => (
              <div className="shop" key={row}>
                <div>
                  <Skeleton width={110} height={16} />
                  <Skeleton width={180} />
                </div>
                <Skeleton width={90} />
              </div>
            ))}
          </div>
        </div>
      </div>
    </Loading>
  )
}
