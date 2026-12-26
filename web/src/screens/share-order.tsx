import { useState } from 'react'
import { stopSharing } from '../api/actions.ts'
import { useData } from '../api/cache.ts'
import type { Share, SharesResponse } from '../api/types.ts'
import { count, formatDate, formatDkk, formatWhen } from '../lib/format.ts'
import { keepFocus } from '../lib/focus.ts'
import { Button } from '../ui/button.tsx'
import { Dialog } from '../ui/dialog.tsx'
import { Field, TextInput } from '../ui/field.tsx'
import { toast, toastError } from '../ui/toast.ts'

const linkOf = (share: Share) => location.origin + share.path

async function copyLink(share: Share) {
  try {
    await navigator.clipboard.writeText(linkOf(share))
    toast('Link copied.')
  } catch {
    toast("The browser didn't allow copying. Select the link and copy it yourself.", { kind: 'error' })
  }
}

/** The link to an order, right after it was made. */
export function ShareDialog({ share, onClose }: { share: Share; onClose: () => void }) {
  const send = async () => {
    try {
      await navigator.share({ title: `Order from ${share.shopName}`, url: linkOf(share) })
    } catch (error) {
      // Closing the phone's menu is an error too, but not one to report.
      if ((error as Error).name !== 'AbortError') toastError(error)
    }
  }
  return (
    <Dialog title={`Share the order from ${share.shopName}`} onClose={onClose}>
      <div className="share-dialog">
        <p>
          Send this link to the person who will buy it. They see this order and nothing else in Shopcom, and need no
          login.
        </p>
        <Field label="Link" hint={`Works until ${formatDate(share.expiresAt)}, or until you stop sharing it.`}>
          <TextInput value={linkOf(share)} onChange={() => {}} readOnly onFocus={(event) => event.target.select()} />
        </Field>
        <div className="form-actions">
          <Button look="primary" icon="copy" onClick={() => void copyLink(share)}>
            Copy link
          </Button>
          {'share' in navigator && (
            <Button icon="share" onClick={() => void send()}>
              Send…
            </Button>
          )}
        </div>
      </div>
    </Dialog>
  )
}

/** The links that work now. They outlive the order in the plan, so they are listed apart from it. */
export function SharedOrders() {
  const { data } = useData<SharesResponse>('/shares')
  if (!data || data.shares.length === 0) return null
  return (
    <section className="shares" aria-labelledby="shares-title">
      <h2 id="shares-title" tabIndex={-1}>
        Shared orders
      </h2>
      <ul className="sheet">
        {data.shares.map((share) => (
          <SharedRow key={share.id} share={share} />
        ))}
      </ul>
    </section>
  )
}

function SharedRow({ share }: { share: Share }) {
  const [busy, setBusy] = useState(false)
  const stop = async () => {
    setBusy(true)
    try {
      await stopSharing(share.id)
      keepFocus()
      toast(`The link to the order from ${share.shopName} no longer works.`)
    } catch (error) {
      toastError(error)
      setBusy(false)
    }
  }
  return (
    <li>
      <div className="shares-text">
        <p className="shares-name">{share.shopName}</p>
        <p className="shares-facts">
          {count(share.lineCount, 'item')}, {formatDkk(share.totalDkk)} Shared {formatWhen(share.createdAt)}. Works until{' '}
          {formatDate(share.expiresAt)}.
        </p>
      </div>
      <div className="order-actions">
        <Button size="small" icon="copy" onClick={() => void copyLink(share)}>
          Copy link
        </Button>
        <Button size="small" look="quiet" busy={busy} writes onClick={() => void stop()}>
          Stop sharing
        </Button>
      </div>
    </li>
  )
}
