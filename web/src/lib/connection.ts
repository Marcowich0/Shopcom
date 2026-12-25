import { useSyncExternalStore } from 'react'

/**
 * - `offline`: this device has no network.
 * - `unreachable`: there is a network, but Shopcom doesn't answer.
 * - `door`: Cloudflare Access, in front of Shopcom, wants a new sign-in.
 */
export type Connection = 'ok' | 'offline' | 'unreachable' | 'door'

let state: Connection = navigator.onLine ? 'ok' : 'offline'
const listeners = new Set<() => void>()
let probe: (() => Promise<unknown>) | null = null
let timer: ReturnType<typeof setTimeout> | undefined
let onBack: (() => void) | null = null

export function connection(): Connection {
  return state
}

export function setConnection(next: Connection) {
  if (next === state) return
  const back = next === 'ok'
  state = next
  for (const listener of listeners) listener()
  clearTimeout(timer)
  if (back) onBack?.()
  else schedule()
}

/** While something is wrong, ask a cheap question now and then until it is right again. */
function schedule() {
  timer = setTimeout(async () => {
    if (document.visibilityState === 'visible' && navigator.onLine) await probe?.().catch(() => {})
    if (state !== 'ok') schedule()
  }, 8000)
}

/** `ask` must call `setConnection` with what it found, as every request does. */
export function watchConnection(ask: () => Promise<unknown>, back: () => void) {
  probe = ask
  onBack = back
  addEventListener('offline', () => setConnection('offline'))
  addEventListener('online', () => void ask().catch(() => {}))
  if (state !== 'ok') schedule()
}

const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useConnection(): Connection {
  return useSyncExternalStore(subscribe, connection)
}

export const whyNoChanges: Record<Exclude<Connection, 'ok'>, string> = {
  offline: "You're offline. You can make changes when you're back online.",
  unreachable: "Shopcom isn't answering. You can make changes when it is back.",
  door: 'Your sign-in has expired. Reload the page to sign in, then try again.',
}
