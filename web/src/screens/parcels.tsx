import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { deleteParcel, retryMail, setParcelStatus } from '../api/actions.ts'
import { store, useData } from '../api/cache.ts'
import { get } from '../api/client.ts'
import type { Mail, MailText, Parcel, ParcelsResponse } from '../api/types.ts'
import { useBusy } from '../lib/busy.ts'
import { count, formatWhen, keepUnits, sentence } from '../lib/format.ts'
import { keepFocus } from '../lib/focus.ts'
import { byUrgency, expectedText, formatDayText, hostOf, mailPieces, parcelTitle, statusText, steps } from '../lib/parcels.ts'
import {
  Empty,
  LoadError,
  Loading,
  Note,
  PageHead,
  ProductImage,
  ShopLink,
  Skeleton,
  StaleNote,
  Variant,
} from '../ui/bits.tsx'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { Icon } from '../ui/icons.tsx'
import { toast, toastError } from '../ui/toast.ts'

const isReading = ({ mails, hasKey }: ParcelsResponse) =>
  hasKey && mails.some(({ state, retryAt }) => state === 'waiting' && !retryAt)

export function ParcelsScreen() {
  // Mails arrive by themselves, so it keeps asking.
  const { data, error, at } = useData<ParcelsResponse>('/parcels', { every: (seen) => (isReading(seen) ? 2000 : 60_000) })
  const [mail, setMail] = useState<Mail | null>(null)
  const retry = () => void store.fetch('/parcels')
  const parcels = byUrgency(data?.parcels ?? [])
  const coming = parcels.filter(({ status }) => status !== 'delivered')
  const delivered = parcels.filter(({ status }) => status === 'delivered')
  const open = (id: number) => setMail(data?.mails.find((other) => other.id === id) ?? null)

  return (
    <div className="reading">
      <PageHead title="Parcels" />
      <StaleNote error={data ? error : null} at={at} retry={retry} />
      {data ? (
        data.parcels.length === 0 && data.mails.length === 0 ? (
          <Empty
            title="No parcels yet"
            action={
              <Link className="button" data-look="primary" to="/settings#parcels">
                Set it up in Settings
              </Link>
            }
          >
            Shopcom follows your parcels from the mails that shops and carriers send you. Forward those mails to it, and
            they show up here.
          </Empty>
        ) : (
          <div className="parcels">
            {!data.hasKey && (
              <Note kind="attention">
                <p>Mails arrive, but Shopcom can't read them without a Claude key.</p>
                <Link className="link" to="/settings#parcels">
                  Add one in Settings
                </Link>
              </Note>
            )}
            {coming.length === 0 && <p className="parcels-none">Nothing is on its way.</p>}
            {coming.map((parcel) => (
              <ParcelCard key={parcel.id} parcel={parcel} mails={data.mails} onMail={open} />
            ))}
            {delivered.length > 0 && <Delivered parcels={delivered} />}
            {data.mails.length > 0 && <Mails mails={data.mails} hasKey={data.hasKey} onOpen={setMail} />}
          </div>
        )
      ) : error ? (
        <LoadError error={error} retry={retry} what="the parcels" />
      ) : (
        <ParcelsSkeleton />
      )}
      {mail && <MailDialog mail={mail} onClose={() => setMail(null)} />}
    </div>
  )
}

function ParcelCard({ parcel, mails, onMail }: { parcel: Parcel; mails: Mail[]; onMail: (id: number) => void }) {
  const [busy, run] = useBusy()
  const title = parcelTitle(parcel)
  const [news] = parcel.events
  const lines = parcel.purchase?.lines ?? []

  const arrived = async () => {
    const before = parcel.status
    keepFocus()
    if (await run(() => setParcelStatus(parcel.id, 'delivered'))) {
      toast(`${title} is delivered.`, {
        action: { label: 'Undo', run: () => void setParcelStatus(parcel.id, before).catch(toastError) },
      })
    }
  }

  return (
    <article className="sheet order parcel">
      <header className="order-head">
        <div>
          <h2>{parcel.shop ?? parcel.carrier ?? 'A parcel'}</h2>
          {(parcel.contents || lines.length === 0) && (
            <p className="parcel-contents">
              {parcel.contents ?? (parcel.orderNumber ? `Order ${parcel.orderNumber}` : 'The mails don’t say what is in it.')}
            </p>
          )}
        </div>
      </header>
      <div className="parcel-state" data-status={parcel.status}>
        <p className="parcel-status">{statusText[parcel.status]}</p>
        <Waiting parcel={parcel} />
        {parcel.status !== 'problem' && (
          <div className="parcel-steps" aria-hidden="true">
            {[1, 2, 3, 4].map((step) => (
              <span key={step} data-done={step <= steps[parcel.status] || undefined} />
            ))}
          </div>
        )}
        {news && (
          <p className="parcel-news">
            {sentence(news.text)} <time dateTime={news.at}>{sentence(whenWhere(news.at, news.place ?? parcel.place))}</time>
          </p>
        )}
      </div>
      {lines.length > 0 && (
        <ul>
          {lines.map((line, n) => (
            <li className="purchase-line" key={n}>
              <ProductImage src={line.imageUrl} size="small" />
              <div>
                <p className="purchase-name">{keepUnits(line.name)}</p>
                <Variant of={line.variant} />
              </div>
              {line.quantity > 1 && <p>{count(line.quantity, 'piece')}</p>}
            </li>
          ))}
        </ul>
      )}
      {(parcel.events.length > 1 || parcel.trackingNumber || parcel.orderNumber) && (
        <details className="parcel-more">
          <summary>
            <Icon name="next" size={16} />
            <span>
              Details<span className="hidden"> of the parcel from {parcel.shop ?? parcel.carrier ?? 'an unknown shop'}</span>
            </span>
          </summary>
          <dl className="settings-facts">
            <Fact name="Carrier" value={parcel.carrier} />
            <Fact name="Tracking number" value={parcel.trackingNumber} />
            <Fact name="Order number" value={parcel.orderNumber} />
          </dl>
          <ol className="parcel-events">
            {parcel.events.map((event, n) => (
              <li key={n}>
                <p>{sentence(event.text)}</p>
                <p className="parcel-when">
                  <time dateTime={event.at}>{whenWhere(event.at, event.place)}</time>
                  {mails.some(({ id }) => id === event.mailId) && (
                    <button type="button" className="link" onClick={() => event.mailId && onMail(event.mailId)}>
                      Read the mail<span className="hidden">: {event.text}</span>
                    </button>
                  )}
                </p>
              </li>
            ))}
          </ol>
        </details>
      )}
      <footer className="purchase-foot parcel-foot">
        {parcel.trackingUrl ? (
          // The address comes from a mail, so it says where it leads.
          <ShopLink href={parcel.trackingUrl} label={`Track it at ${hostOf(parcel.trackingUrl)} (opens in a new tab)`}>
            Track it at {hostOf(parcel.trackingUrl)}
          </ShopLink>
        ) : (
          <span />
        )}
        <div className="order-actions">
          <Button size="small" icon="check" busy={busy} writes onClick={() => void arrived()}>
            Delivered<span className="hidden">: {title}</span>
          </Button>
          <RemoveButton parcel={parcel} />
        </div>
      </footer>
    </article>
  )
}

const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

const whenWhere = (at: string, place: string | null) => capital(formatWhen(at)) + (place ? `, ${place}` : '')

/** What Marc wants to know at a glance: when it comes, or where to get it. */
function Waiting({ parcel }: { parcel: Parcel }) {
  const { status, pickupPlace, pickupCode, pickupBy } = parcel
  const expected = expectedText(parcel)
  if (status === 'ready_for_pickup') {
    return (
      <>
        {(pickupPlace || pickupBy) && (
          <p>
            {sentence([pickupPlace, pickupBy && `until ${formatDayText(pickupBy)}`].filter(Boolean).join(', '))}
          </p>
        )}
        {pickupCode && (
          <p>
            Code <b className="parcel-code">{pickupCode}</b>
          </p>
        )}
      </>
    )
  }
  return expected && status !== 'out_for_delivery' ? <p>{sentence(`Expected ${expected}`)}</p> : null
}

function Fact({ name, value }: { name: string; value: string | null }) {
  if (!value) return null
  return (
    <div>
      <dt>{name}</dt>
      <dd>{value}</dd>
    </div>
  )
}

function RemoveButton({ parcel }: { parcel: Parcel }) {
  const [busy, run] = useBusy()
  const title = parcelTitle(parcel)
  const remove = async () => {
    keepFocus()
    if (await run(() => deleteParcel(parcel.id))) toast(`Removed: ${title}.`)
  }
  return (
    <Button size="small" look="quiet" busy={busy} writes onClick={() => void remove()}>
      Remove<span className="hidden">: {title}</span>
    </Button>
  )
}

function Delivered({ parcels }: { parcels: Parcel[] }) {
  return (
    <section className="shares" aria-labelledby="delivered-title">
      <h2 id="delivered-title">Delivered</h2>
      <ul className="sheet">
        {parcels.map((parcel) => (
          <li key={parcel.id}>
            <div className="shares-text">
              <p className="shares-name">{parcelTitle(parcel)}</p>
              <p className="shares-facts">
                {[parcel.shop !== parcelTitle(parcel) && parcel.shop, capital(formatWhen(parcel.statusAt))].filter(Boolean).join(', ')}
              </p>
            </div>
            <RemoveButton parcel={parcel} />
          </li>
        ))}
      </ul>
    </section>
  )
}

// --- Mails ---

const fewMails = 5

function Mails({ mails, hasKey, onOpen }: { mails: Mail[]; hasKey: boolean; onOpen: (mail: Mail) => void }) {
  const [all, setAll] = useState(false)
  const shown = all ? mails : mails.slice(0, fewMails)
  return (
    <section className="shares" aria-labelledby="mails-title">
      <h2 id="mails-title">Mails</h2>
      <p className="mails-text">What was forwarded to Shopcom. Each mail is deleted after two weeks.</p>
      <ul className="sheet">
        {shown.map((mail) => (
          <MailRow key={mail.id} mail={mail} hasKey={hasKey} onOpen={() => onOpen(mail)} />
        ))}
      </ul>
      {shown.length < mails.length && (
        <Button size="small" className="mails-more" onClick={() => setAll(true)}>
          Show all {mails.length}
        </Button>
      )}
    </section>
  )
}

function mailOutcome({ state, summary, error }: Mail, hasKey: boolean): string {
  if (error) return error
  if (state === 'waiting') return hasKey ? 'Being read.' : 'Waits for a Claude key.'
  return summary ?? 'Read.'
}

function MailRow({ mail, hasKey, onOpen }: { mail: Mail; hasKey: boolean; onOpen: () => void }) {
  const [busy, run] = useBusy()
  const subject = mail.subject || 'No subject'
  return (
    <li>
      <div className="shares-text">
        <p className="shares-name">{subject}</p>
        <p className={mail.state === 'failed' ? 'offer-error' : 'shares-facts'}>{mailOutcome(mail, hasKey)}</p>
        <p className="shares-facts">
          {mail.from}, {formatWhen(mail.receivedAt)}
        </p>
      </div>
      <div className="order-actions">
        {(mail.state === 'failed' || mail.retryAt) && (
          <Button size="small" busy={busy} writes onClick={() => void run(() => retryMail(mail.id))}>
            Try again<span className="hidden">: {subject}</span>
          </Button>
        )}
        <Button size="small" onClick={onOpen}>
          Open<span className="hidden">: {subject}</span>
        </Button>
      </div>
    </li>
  )
}

/** The text is not kept on the device, as other data is: a mail can hold anything. */
function MailDialog({ mail, onClose }: { mail: Mail; onClose: () => void }) {
  const [text, setText] = useState<MailText | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    let gone = false
    get<MailText>(`/mails/${mail.id}`).then(
      (found) => gone || setText(found),
      (problem: unknown) => gone || setError((problem as Error).message),
    )
    return () => {
      gone = true
    }
  }, [mail.id])
  return (
    <Dialog title={mail.subject || 'No subject'} onClose={onClose} wide>
      <p className="mail-from">
        {mail.from}, {formatWhen(mail.receivedAt)}
      </p>
      {text ? (
        <div className="mail-text">
          {mailPieces(text.text, text.links).map((piece, n) =>
            typeof piece === 'string' ? (
              piece
            ) : (
              <a key={n} className="mail-link" href={piece.href} target="_blank" rel="noopener noreferrer" title={piece.href}>
                {piece.host}
                <span className="hidden"> (opens in a new tab)</span>
              </a>
            ),
          )}
          {text.cut && '\n\n… The rest was too long to keep.'}
        </div>
      ) : error ? (
        <p role="alert">{error}</p>
      ) : (
        <Loading label="the mail">
          <Skeleton width="80%" />
        </Loading>
      )}
    </Dialog>
  )
}

function ParcelsSkeleton() {
  return (
    <Loading label="the parcels">
      <div className="parcels">
        {[1, 2].map((card) => (
          <div className="sheet order" key={card}>
            <div className="order-head">
              <Skeleton width={140} height={20} />
            </div>
            <div className="parcel-state">
              <Skeleton width={120} height={18} />
              <Skeleton width="60%" />
            </div>
          </div>
        ))}
      </div>
    </Loading>
  )
}
