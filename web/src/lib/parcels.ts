import type { Parcel, ParcelStatus } from '../api/types.ts'
import { formatDate, formatDay, itemTitle } from './format.ts'

export const statusText: Record<ParcelStatus, string> = {
  ordered: 'Ordered',
  shipped: 'On its way',
  out_for_delivery: 'Out for delivery',
  ready_for_pickup: 'Ready to pick up',
  delivered: 'Delivered',
  problem: 'Something is wrong',
}

/** How many of the four steps to the door are done. A problem says nothing about that. */
export const steps: Record<ParcelStatus, number> = {
  ordered: 1,
  shipped: 2,
  out_for_delivery: 3,
  ready_for_pickup: 3,
  delivered: 4,
  problem: 0,
}

// What Marc has to do something about comes first.
const urgency: ParcelStatus[] = ['ready_for_pickup', 'problem', 'out_for_delivery', 'shipped', 'ordered', 'delivered']

const day = (parcel: Parcel) => parcel.expectedFrom ?? '9999'

export function byUrgency(parcels: Parcel[]): Parcel[] {
  return parcels.toSorted(
    (a, b) =>
      urgency.indexOf(a.status) - urgency.indexOf(b.status) ||
      (a.status === 'delivered' ? 0 : day(a).localeCompare(day(b))) ||
      b.statusAt.localeCompare(a.statusAt),
  )
}

/** What a parcel is called in a message. */
export function parcelTitle(parcel: Parcel): string {
  const [first] = parcel.purchase?.lines ?? []
  return parcel.contents ?? (first && itemTitle(first)) ?? parcel.shop ?? parcel.carrier ?? 'The parcel'
}

/** A day without a time, such as `2026-12-31`, in this time zone. */
function dayOf(text: string): Date {
  const [year = 0, month = 1, date = 1] = text.split('-').map(Number)
  return new Date(year, month - 1, date)
}

/** `today`, `tomorrow`, `31. dec.` */
export function formatDayText(text: string, now = new Date()): string {
  const date = dayOf(text)
  const days = Math.round((date.getTime() - new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()) / 864e5)
  if (days === 0) return 'today'
  if (days === 1) return 'tomorrow'
  if (days === -1) return 'yesterday'
  return date.getFullYear() === now.getFullYear() ? formatDay(date) : formatDate(date)
}

/** When a parcel is expected: `tomorrow`, or `29. dec. to 31. dec.` */
export function expectedText({ expectedFrom, expectedTo }: Parcel, now = new Date()): string | null {
  if (!expectedFrom) return null
  const from = formatDayText(expectedFrom, now)
  return !expectedTo || expectedTo === expectedFrom ? from : `${from} to ${formatDayText(expectedTo, now)}`
}

type MailPiece = string | { href: string; host: string }

/** The text of a mail in pieces: words, and links with where they lead. */
export function mailPieces(text: string, links: string[]): MailPiece[] {
  // Every second piece is the number of a link.
  return text.split(/\[link (\d+): [^\]]*\]/).flatMap((piece, n): MailPiece[] => {
    if (n % 2 === 0) return piece ? [piece] : []
    const href = links[Number(piece) - 1]
    // A mail can also write such a thing itself. Only the server's own links count.
    if (!href || !URL.canParse(href)) return [`[link ${piece}]`]
    const { protocol, host } = new URL(href)
    return protocol === 'https:' || protocol === 'http:' ? [{ href, host }] : [`[link ${piece}]`]
  })
}

export const hostOf = (url: string): string => (URL.canParse(url) ? new URL(url).host.replace(/^www\./, '') : url)
