// Danish number, currency and date order, with English words.

const amount = new Intl.NumberFormat('da-DK', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})
const whole = new Intl.NumberFormat('da-DK', { maximumFractionDigits: 0 })

const nbsp = '\u00a0'

/** An amount for columns and prices: `1.234,50 kr.` */
export function formatDkk(ore: number): string {
  return `${formatAmount(ore)}${nbsp}kr.`
}

/** An amount for sentences, without empty øre: `50 kr.`, but `49,50 kr.` */
export function formatDkkShort(ore: number): string {
  return ore % 100 === 0 ? `${sign(whole.format(ore / 100))}${nbsp}kr.` : formatDkk(ore)
}

/** The number alone, as Marc would type it: `1.234,50` */
export function formatAmount(ore: number): string {
  return sign(amount.format(ore / 100))
}

const symbols: Record<string, string> = { EUR: '\u20ac', USD: '$', GBP: '\u00a3' }

/** A price in its original currency: `€19,99`, `219,00 SEK`. Currencies without cents keep none. */
export function formatMoney(money: { minor: number; currency: string }): string {
  let digits = 2
  try {
    digits =
      new Intl.NumberFormat('da-DK', { style: 'currency', currency: money.currency }).resolvedOptions()
        .maximumFractionDigits ?? 2
  } catch {
    // An unknown currency code: show it as it came.
  }
  const value = new Intl.NumberFormat('da-DK', {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  }).format(money.minor / 10 ** digits)
  if (money.currency === 'DKK') return `${value}${nbsp}kr.`
  const symbol = symbols[money.currency]
  return symbol ? `${symbol}${value}` : `${value}${nbsp}${money.currency}`
}

/** Hyphen-minus becomes a real minus sign. */
function sign(text: string): string {
  return text.replace('-', '\u2212')
}

/**
 * Reads an amount as typed or pasted and returns øre, or null when it is not a clear
 * amount. `1.234,50`, `1234,5`, `1.234`, `299,-` and `kr. 49.95` all work.
 */
export function parseDkk(input: string): number | null {
  const text = input
    .normalize('NFKC')
    .replace(/\s/g, '')
    .replace(/^(kr\.?|dkk)/i, '')
    .replace(/(kr\.?|dkk)$/i, '')
    .replace(/[,.][-\u2013\u2014]$/, '')
  if (!/^[\d.,]+$/.test(text)) return null

  const comma = text.lastIndexOf(',')
  const dot = text.lastIndexOf('.')
  let integer = text
  let decimals = ''
  if (comma >= 0 && dot >= 0) {
    // Both are used, so the last one is the decimal mark.
    const mark = Math.max(comma, dot)
    integer = text.slice(0, mark)
    decimals = text.slice(mark + 1)
    if (!grouped(integer, comma > dot ? '.' : ',')) return null
    if (!/^\d{1,2}$/.test(decimals)) return null
  } else if (comma >= 0) {
    integer = text.slice(0, comma)
    decimals = text.slice(comma + 1)
    // `1,234` could be 1.234 kr. or a typing mistake. Better to ask than to guess.
    if (!/^\d{1,2}$/.test(decimals)) return null
  } else if (dot >= 0 && !grouped(text, '.')) {
    integer = text.slice(0, dot)
    decimals = text.slice(dot + 1)
    if (!/^\d{1,2}$/.test(decimals)) return null
  }

  const digits = integer.replace(/[.,]/g, '')
  if (!/^\d{1,8}$/.test(digits) || (!/^\d+$/.test(integer) && !grouped(integer, '.') && !grouped(integer, ','))) {
    return null
  }
  return Number(digits) * 100 + Number(decimals.padEnd(2, '0'))
}

/** True for digits alone, or digits in groups of three with the given mark between them. */
function grouped(text: string, mark: '.' | ','): boolean {
  return (mark === '.' ? /^(\d+|\d{1,3}(\.\d{3})+)$/ : /^(\d+|\d{1,3}(,\d{3})+)$/).test(text)
}

const months = ['jan.', 'feb.', 'mar.', 'apr.', 'may', 'june', 'july', 'aug.', 'sep.', 'oct.', 'nov.', 'dec.']
const fullMonths = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
]

/** `25. dec. 2026` */
export function formatDate(value: string | Date): string {
  const date = new Date(value)
  return `${formatDay(date)} ${date.getFullYear()}`
}

/** `25. dec.` */
export function formatDay(value: string | Date): string {
  const date = new Date(value)
  return `${date.getDate()}.${nbsp}${months[date.getMonth()]}`
}

/** `December 2026` */
export function formatMonth(value: string | Date): string {
  const date = new Date(value)
  return `${fullMonths[date.getMonth()]} ${date.getFullYear()}`
}

export function formatTime(value: string | Date): string {
  const date = new Date(value)
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
}

/** `just now`, `today 14:05`, `yesterday 14:05`, `tomorrow 06:00`, `12. dec.` or `12. dec. 2025` */
export function formatWhen(value: string | Date, now = new Date()): string {
  const date = new Date(value)
  const age = now.getTime() - date.getTime()
  if (age >= 0 && age < 60_000) return 'just now'
  const midnight = (days: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() + days)
  if (date >= midnight(-1) && date < midnight(2)) {
    const day = date < midnight(0) ? 'yesterday' : date < midnight(1) ? 'today' : 'tomorrow'
    return `${day} ${formatTime(date)}`
  }
  return date.getFullYear() === now.getFullYear() ? formatDay(date) : formatDate(date)
}

/** `1 order`, `3 orders` */
export function count(n: number, one: string, many = `${one}s`): string {
  return `${whole.format(n)}${nbsp}${n === 1 ? one : many}`
}

/** A product name short enough for a message. Shops write very long ones. */
export function shorten(name: string, most = 44): string {
  if (name.length <= most) return name
  return `${name.slice(0, most).replace(/[\s,.(-]+\S*$/, '')}\u2026`
}

/** `Black (10101) / Refill / 1 kg` as shops write it, as `Black (10101), Refill, 1 kg`. */
export function variantText(variant: string): string {
  return variant.split(' / ').join(', ')
}

/** What an item is called in a message. */
export function itemTitle({ name, variant }: { name: string; variant?: string | null }): string {
  return variant ? `${shorten(name, 28)}, ${shorten(variantText(variant), 28)}` : shorten(name)
}

/** The price of each when `quantity` are bought, with the shop's quantity discounts. */
export function unitPriceAt(
  offer: { priceDkk: number | null; manual: boolean; quantityPrices: { from: number; priceDkk: number }[] },
  quantity: number,
): number | null {
  const discount = offer.manual ? undefined : offer.quantityPrices.findLast((step) => step.from <= quantity)
  return offer.priceDkk === null ? null : (discount?.priceDkk ?? offer.priceDkk)
}

/** Ends a sentence, unless a date or an amount already did: `12. dec.`, `50 kr.` */
export function sentence(text: string): string {
  return /[.!?]$/.test(text) ? text : `${text}.`
}

/** The shop's own words about delivery, with the usual Danish ones in English. */
export function deliveryText(text: string): string {
  return text
    .replace(/(\d)\s*-\s*(\d)/g, '$1\u2013$2')
    .replace(/(^|\D)1 (hverdag|arbejdsdag)\b/gi, '$11 working day')
    .replace(/\b(hverdage?|arbejdsdage?)\b/gi, 'working days')
    .replace(/\bdage\b/gi, 'days')
    .replace(/\bi morgen\b/gi, 'tomorrow')
}

/** Keeps a number and its unit on one line in a product name: `128 GB`, `3.5 m`. */
export function keepUnits(name: string): string {
  return name.replace(/(\d) (?=(?:[KMGT]B|[KMGT]?B\/s|[mckμ]?m|[kmM]?[VAW]|k?g|m?l|cm|Hz|MP|pcs|stk)\b)/g, `$1${nbsp}`)
}
