import { useEffect, useSyncExternalStore } from 'react'
import { connection, useConnection, watchConnection } from '../lib/connection.ts'
import { type Persisted, type Snapshot, Store } from '../lib/store.ts'
import { ApiError, get, request, whenSignedOut } from './client.ts'

// The cache keys are the paths of the API: `/items`, `/items/12`, `/plan` …

export const store = new Store((key) => get(key))

// --- Kept on the device, so the last-seen data can be read offline ---

// Another number when the data gets another shape. Older data is dropped below.
const savedKey = 'shopcom.data.v2'
const oldKeys = ['shopcom.data.v1']
const imagesCache = 'shopcom-images'
let saving: ReturnType<typeof setTimeout> | undefined

function save() {
  clearTimeout(saving)
  if (session !== 'in') return
  const data = store.dump()
  try {
    localStorage.setItem(savedKey, JSON.stringify(data))
  } catch {
    // Full. The list and the plan matter more than single items.
    for (const key of Object.keys(data)) if (key.startsWith('/items/')) delete data[key]
    try {
      localStorage.setItem(savedKey, JSON.stringify(data))
    } catch {
      localStorage.removeItem(savedKey)
    }
  }
}

store.onChange = () => {
  clearTimeout(saving)
  saving = setTimeout(save, 400)
}
addEventListener('pagehide', save)

function forget() {
  clearTimeout(saving)
  store.clear()
  localStorage.removeItem(savedKey)
  void globalThis.caches?.delete(imagesCache)
}

// --- Session ---

/**
 * `unknown` is only seen before the first answer, on a device with nothing saved, and
 * `failed` when that answer was an error.
 */
export type SessionState = 'unknown' | 'failed' | 'in' | 'out' | 'expired'

let session: SessionState = 'unknown'
const sessionListeners = new Set<() => void>()
const otherTabs = new BroadcastChannel('shopcom')

/** How one signs in, or null until the server has said so. */
export type SignInMethod = 'password' | 'google'
let method: SignInMethod | null = null

function setMethod(next: SignInMethod) {
  if (method === next) return
  method = next
  for (const listener of sessionListeners) listener()
}

function setSession(next: SessionState) {
  if (session === next) return
  session = next
  for (const listener of sessionListeners) listener()
}

export function signedIn() {
  setSession('in')
  otherTabs.postMessage('in')
}

/** Drops everything this device remembers about the session. */
export function signedOut(reason: 'out' | 'expired') {
  if (session === 'out' || session === 'expired') return
  setSession(reason)
  forget()
  otherTabs.postMessage('out')
}

let checkAgain: ReturnType<typeof setTimeout> | undefined

export async function checkSession() {
  clearTimeout(checkAgain)
  try {
    const { data } = await request<{ authenticated: boolean; method: SignInMethod }>('GET', '/session')
    setMethod(data.method)
    if (data.authenticated) setSession('in')
    else if (session === 'in') signedOut('expired')
    else setSession('out')
  } catch (error) {
    // Without a connection, the banner says so. What was saved stays readable.
    if (error instanceof ApiError && (session === 'unknown' || session === 'failed')) {
      setSession('failed')
      checkAgain = setTimeout(() => void checkSession(), 8000)
    }
  }
}

function onSession(listener: () => void) {
  sessionListeners.add(listener)
  return () => sessionListeners.delete(listener)
}

export const useSession = (): SessionState => useSyncExternalStore(onSession, () => session)
export const useSignInMethod = (): SignInMethod | null => useSyncExternalStore(onSession, () => method)

export function startCache() {
  try {
    for (const key of oldKeys) localStorage.removeItem(key)
    const saved = localStorage.getItem(savedKey)
    if (saved) {
      store.restore(JSON.parse(saved) as Persisted)
      session = 'in'
    }
  } catch {
    localStorage.removeItem(savedKey)
  }
  whenSignedOut(() => signedOut('expired'))
  otherTabs.addEventListener('message', (event) => {
    if (event.data === 'out' && session === 'in') {
      setSession('out')
      forget()
    }
    if (event.data === 'in' && session !== 'in') setSession('in')
  })
  watchConnection(
    () => request('GET', '/health'),
    () => {
      void checkSession()
      refetchShown()
    },
  )
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') refetchShown()
  })
  void checkSession()
}

// --- Reading ---

const shown = new Map<string, number>()

function refetchShown() {
  if (session !== 'in' || connection() === 'offline') return
  for (const key of shown.keys()) void store.fetch(key)
}

/**
 * Data for one API path. Asks again when shown, unless it was asked for a moment ago.
 * `every` decides from the data whether to keep asking, and how many milliseconds apart.
 */
export function useData<T>(key: string, options: { every?: (data: T) => number | false } = {}): Snapshot<T> {
  const snapshot = useSyncExternalStore(
    (listener) => store.subscribe(key, listener),
    () => store.get<T>(key),
  )
  useEffect(() => {
    shown.set(key, (shown.get(key) ?? 0) + 1)
    const { at } = store.get(key)
    if (store.isStale(key) || at === null || Date.now() - at > 5000) void store.fetch(key)
    return () => {
      const left = (shown.get(key) ?? 1) - 1
      if (left > 0) shown.set(key, left)
      else shown.delete(key)
    }
  }, [key])

  const { data } = snapshot
  const every = data !== undefined && (options.every?.(data) ?? false)
  const online = useConnection() === 'ok'
  useEffect(() => {
    if (!every || !online) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout>
    // Waits for each answer, so a slow server is never asked twice at once.
    const next = () => {
      timer = setTimeout(async () => {
        if (document.visibilityState === 'visible') await store.fetch(key)
        if (!stopped) next()
      }, every)
    }
    next()
    return () => {
      stopped = true
      clearTimeout(timer)
    }
  }, [key, every, online])

  return snapshot
}
