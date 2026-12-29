import { type FormEvent, type ReactNode, useEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router'
import {
  changePassword,
  deleteToken,
  makeToken,
  refreshAll,
  saveKey,
  saveShippingRule,
  signOut,
} from '../api/actions.ts'
import { signedOut, store, useData, useSignInMethod } from '../api/cache.ts'
import { ApiError } from '../api/client.ts'
import type { ItemsResponse, Key, KeyName, Settings, Shop, TokenName, TokensResponse } from '../api/types.ts'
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
  const method = useSignInMethod()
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
          <FarnellBlock saved={data.keys.farnell} />
          {/* Not in what an older version saved on this device. */}
          <ParcelsBlock saved={data.keys.anthropic ?? { set: false, hint: null }} />
          <AgentsBlock />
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
      {method === 'password' && <PasswordBlock />}
      <SignOutBlock version={data?.version ?? null} />
    </div>
  )
}

function Block({
  id,
  title,
  text,
  children,
}: {
  id?: string
  title: string
  text?: ReactNode
  children: ReactNode
}) {
  const ref = useRef<HTMLElement>(null)
  // The block is only there once the settings are, so the browser can't find it by itself.
  const { hash } = useLocation()
  useEffect(() => {
    if (id && hash === `#${id}`) ref.current?.scrollIntoView()
  }, [id, hash])
  return (
    <section ref={ref} id={id} className="settings-block">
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

// --- Keys ---

function KeyForm({ name, shop, saved }: { name: KeyName; shop: string; saved: Key }) {
  const [value, setValue] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, run] = useBusy()

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!value.trim()) {
      setError('Paste the key first.')
      return
    }
    if (await run(() => saveKey(name, value.trim()))) {
      setValue('')
      toast(`Saved the ${shop} key.`)
    }
  }
  const remove = async () => {
    if (await run(() => saveKey(name, null))) toast(`Removed the ${shop} key.`)
  }

  return (
    <>
      {saved.set && (
        <div className="key-set">
          <p>
            A {shop} key is set{saved.hint && <span className="key-hint"> {saved.hint}</span>}
          </p>
          <Button size="small" writes onClick={() => void remove()}>
            Remove<span className="hidden"> the {shop} key</span>
          </Button>
        </div>
      )}
      <form className="inline-form" onSubmit={(event) => void submit(event)} noValidate>
        <Field
          label={saved.set ? `Replace the ${shop} key with` : `${shop} API key`}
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
          Save<span className="hidden"> the {shop} key</span>
        </Button>
      </form>
    </>
  )
}

function FarnellBlock({ saved }: { saved: Key }) {
  return (
    <Block
      title="Farnell"
      text="Optional. Farnell only answers apps that have a key for its product search API. Without one, a Farnell link still gives the brand and part number."
    >
      <KeyForm name="farnell" shop="Farnell" saved={saved} />
    </Block>
  )
}

// --- Parcels and agents ---

function ParcelsBlock({ saved }: { saved: Key }) {
  const address = `${location.origin}/api/mail`
  return (
    <Block
      id="parcels"
      title="Parcels"
      text={
        <>
          Optional. Shopcom follows your parcels from the mails you forward to it. Claude, an AI from Anthropic, reads
          each one, which costs a few øre at most. The mail, the parcels you wait for and the names of what you bought
          lately are sent to Anthropic for that.
        </>
      }
    >
      <KeyForm name="anthropic" shop="Claude" saved={saved} />
      <h3 className="steps-title">Forwarding</h3>
      <p className="steps-text">
        The service that receives your forwarded mails hands them over at this address, with a token. The README of
        Shopcom shows how to set one up.
      </p>
      <Copyable text={address} what="the address" />
      <TokenForm name="mail" what="mail token" />
    </Block>
  )
}

function AgentsBlock() {
  return (
    <Block
      title="Agents"
      text="Optional. With a token, an agent such as Claude Code can add items, change them, and look up prices, the buying plan and parcels. It can't delete anything or mark it as purchased."
    >
      <TokenForm
        name="mcp"
        what="agent token"
        command={(token) =>
          `claude mcp add --transport http --scope user shopcom ${location.origin}/mcp --header "Authorization: Bearer ${token}"`
        }
      />
    </Block>
  )
}

function Copyable({ text, what }: { text: string; what: string }) {
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      toast('Copied.')
    } catch {
      toast("The browser didn't allow copying. Select the text and copy it yourself.", { kind: 'error' })
    }
  }
  return (
    <div className="copy">
      <code>{text}</code>
      <Button size="small" icon="copy" onClick={() => void copy()}>
        Copy<span className="hidden"> {what}</span>
      </Button>
    </div>
  )
}

/** Makes and removes a token. It can only be seen right after it was made. */
function TokenForm({ name, what, command }: { name: TokenName; what: string; command?: (token: string) => string }) {
  const { data, error } = useData<TokensResponse>('/tokens')
  const [made, setMade] = useState<string | null>(null)
  const [busy, run] = useBusy()
  const token = data?.tokens[name]
  if (!token) return error ? <p role="alert">{error.message}</p> : <Skeleton width={180} />

  const make = () => run(async () => setMade(await makeToken(name)))
  const remove = async () => {
    if (await run(() => deleteToken(name))) {
      setMade(null)
      toast(`Removed the ${what}.`)
    }
  }
  return (
    <>
      {made && (
        <div className="token-made" role="status">
          <p>This is the new {what}. Copy it now, because it's never shown again.</p>
          <Copyable text={made} what={`the ${what}`} />
          {command && (
            <>
              <p>For Claude Code, run this instead:</p>
              <Copyable text={command(made)} what="the command" />
            </>
          )}
        </div>
      )}
      {token.set && (
        <p className="steps-text">
          There is {what === 'agent token' ? 'an' : 'a'} {what}, made {formatWhen(token.createdAt ?? '')}.{' '}
          {sentence(token.usedAt ? `Last used ${formatWhen(token.usedAt)}` : 'It has not been used yet')}
        </p>
      )}
      <div className="order-actions">
        <Button size="small" busy={busy} writes onClick={() => void make()}>
          {token.set ? `Replace the ${what}` : `Make ${what === 'agent token' ? 'an' : 'a'} ${what}`}
        </Button>
        {token.set && (
          <Button size="small" look="quiet" busy={busy} writes onClick={() => void remove()}>
            Remove<span className="hidden"> the {what}</span>
          </Button>
        )}
      </div>
    </>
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
