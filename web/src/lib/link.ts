/** Finds the product link in what was pasted or shared. Android apps often put it inside text. */
export function findLink(...sources: (string | null | undefined)[]): string | null {
  for (const source of sources) {
    const text = source?.trim()
    if (!text) continue
    const match = /https?:\/\/[^\s<>"']+/i.exec(text)
    const candidate = match ? trimEnd(match[0]) : bareLink(text)
    if (!candidate) continue
    try {
      const url = new URL(candidate)
      if (/^https?:$/.test(url.protocol) && url.hostname.includes('.')) return url.href
    } catch {
      // Not a link after all. Try the next source.
    }
  }
  return null
}

/** `www.proshop.dk/…` or `proshop.dk/…`, typed or copied without `https://`. */
function bareLink(text: string): string | null {
  return /^([a-z0-9-]+\.)+[a-z]{2,}(\/\S*)?$/i.test(text) ? `https://${text}` : null
}

/** Drops punctuation that belongs to the sentence around the link. */
function trimEnd(link: string): string {
  let end = link.replace(/[.,;:!?]+$/, '')
  if (end.endsWith(')') && !end.includes('(')) end = end.slice(0, -1)
  return end
}

/** `proshop.dk` */
export function hostOf(link: string): string {
  try {
    return new URL(link).hostname.replace(/^www\./, '')
  } catch {
    return link
  }
}

/** A shop name guessed from its address: `www.elgiganten.dk` becomes `Elgiganten`. */
export function shopNameFrom(link: string): string {
  const parts = hostOf(link).split('.')
  const name = parts.length > 1 ? parts[parts.length - 2] : parts[0]
  return name ? name.charAt(0).toUpperCase() + name.slice(1) : ''
}

/**
 * A product name guessed from the words in a link, for when the shop refuses to be read.
 * Only a starting point in a form, so it returns nothing rather than something odd.
 */
export function productNameFrom(link: string): string {
  let path: string
  try {
    path = decodeURIComponent(new URL(link).pathname)
  } catch {
    return ''
  }
  const words = path
    .split('/')
    .map((part) => part.replace(/\.html?$/i, ''))
    .filter((part) => (part.match(/[-_]/g)?.length ?? 0) >= 2 && /[a-z]{3}/i.test(part))
    .sort((a, b) => b.length - a.length)[0]
  if (!words) return ''
  const name = words.replace(/[-_]+/g, ' ').trim()
  return name.charAt(0).toUpperCase() + name.slice(1)
}
