// A small cache for what the server sent. It has three jobs:
//
// - Every screen that shows the same thing shows the same version of it.
// - A change shows at once, as a patch on top of the server's version. When the server
//   has answered, the patch goes away: the answer replaces it, or the old value is back.
// - An answer to a question asked before a change can't overwrite the change.

export type Snapshot<T = unknown> = {
  data: T | undefined
  error: Error | null
  loading: boolean
  /** When the data came from the server, in milliseconds. */
  at: number | null
}

export type Patch<T = unknown> = { key: string; apply: (data: T) => T }

type Entry = {
  base: unknown
  patches: { id: number; apply: (data: unknown) => unknown }[]
  /** Raised by every change, so an answer that started before it is recognised. */
  epoch: number
  inFlight: Promise<void> | null
  again: boolean
  stale: boolean
  snapshot: Snapshot
  listeners: Set<() => void>
}

export type Persisted = Record<string, { data: unknown; at: number }>

const empty: Snapshot = { data: undefined, error: null, loading: false, at: null }

export class Store {
  readonly #load: (key: string) => Promise<unknown>
  readonly #entries = new Map<string, Entry>()
  readonly #queues = new Map<string, Promise<unknown>>()
  #patchId = 0
  /** Raised by `clear`, so answers for a previous session are thrown away. */
  #session = 0
  /** Called after server data changed. */
  onChange: (() => void) | null = null

  constructor(load: (key: string) => Promise<unknown>) {
    this.#load = load
  }

  #entry(key: string): Entry {
    let entry = this.#entries.get(key)
    if (!entry) {
      entry = {
        base: undefined,
        patches: [],
        epoch: 0,
        inFlight: null,
        again: false,
        stale: true,
        snapshot: empty,
        listeners: new Set(),
      }
      this.#entries.set(key, entry)
    }
    return entry
  }

  get<T>(key: string): Snapshot<T> {
    return (this.#entries.get(key)?.snapshot ?? empty) as Snapshot<T>
  }

  subscribe(key: string, listener: () => void): () => void {
    const entry = this.#entry(key)
    entry.listeners.add(listener)
    return () => entry.listeners.delete(listener)
  }

  #publish(entry: Entry, change: Partial<Snapshot> = {}) {
    const data =
      entry.base === undefined
        ? undefined
        : entry.patches.reduce<unknown>((value, patch) => patch.apply(value), entry.base)
    entry.snapshot = { ...entry.snapshot, ...change, data }
    for (const listener of entry.listeners) listener()
  }

  /** Asks the server again. Calls made while an answer is on its way share it. */
  fetch(key: string): Promise<void> {
    const entry = this.#entry(key)
    if (entry.inFlight) return entry.inFlight
    const run = this.#fetch(key, entry).finally(() => {
      if (entry.inFlight !== run) return
      entry.inFlight = null
      if (entry.again) {
        entry.again = false
        void this.fetch(key)
      }
    })
    entry.inFlight = run
    return run
  }

  async #fetch(key: string, entry: Entry): Promise<void> {
    const { epoch } = entry
    const session = this.#session
    this.#publish(entry, { loading: true })
    try {
      const data = await this.#load(key)
      if (session !== this.#session) return
      if (epoch !== entry.epoch) {
        entry.again = true
        return
      }
      entry.base = data
      entry.stale = false
      this.#publish(entry, { error: null, loading: false, at: Date.now() })
      this.onChange?.()
    } catch (error) {
      if (session !== this.#session) return
      this.#publish(entry, { error: error as Error, loading: false })
    }
  }

  /** Stores an answer the server gave to a change. */
  set<T>(key: string, data: T) {
    const entry = this.#entry(key)
    entry.base = data
    entry.epoch++
    entry.stale = false
    this.#publish(entry, { error: null, at: Date.now() })
    this.onChange?.()
  }

  /** Changes the server's version, when it is known. */
  update<T>(key: string, change: (data: T) => T) {
    const base = this.#entries.get(key)?.base
    if (base !== undefined) this.set(key, change(base as T))
  }

  remove(key: string) {
    const entry = this.#entries.get(key)
    if (!entry) return
    entry.base = undefined
    entry.epoch++
    entry.stale = true
    this.#publish(entry, { error: null, at: null })
    this.onChange?.()
  }

  /** Marks data as out of date. What is on screen is asked for again now, the rest when shown. */
  invalidate(...keys: string[]) {
    for (const key of keys) {
      const entry = this.#entries.get(key)
      if (!entry) continue
      entry.stale = true
      entry.epoch++
      if (entry.listeners.size === 0) continue
      if (entry.inFlight) entry.again = true
      else void this.fetch(key)
    }
  }

  isStale(key: string): boolean {
    return this.#entries.get(key)?.stale ?? true
  }

  /**
   * Shows a change at once and sends it. Changes in the same scope are sent one at a time,
   * in order. `done` puts the server's answer in place before the patches are lifted.
   */
  async mutate<R>(change: {
    scope: string
    // Each patch knows its own data type. The key decides which one is right.
    // oxlint-disable-next-line typescript/no-explicit-any
    patches: Patch<any>[]
    send: () => Promise<R>
    done?: (result: R) => void
  }): Promise<R> {
    const id = ++this.#patchId
    const session = this.#session
    const touched = change.patches.map((patch) => {
      const entry = this.#entry(patch.key)
      entry.patches.push({ id, apply: patch.apply as (data: unknown) => unknown })
      return entry
    })
    for (const entry of new Set(touched)) this.#publish(entry)

    const before = this.#queues.get(change.scope) ?? Promise.resolve()
    const run = before.then(change.send, change.send)
    this.#queues.set(change.scope, run)
    try {
      const result = await run
      if (session === this.#session) change.done?.(result)
      return result
    } finally {
      if (this.#queues.get(change.scope) === run) this.#queues.delete(change.scope)
      for (const entry of new Set(touched)) {
        entry.patches = entry.patches.filter((patch) => patch.id !== id)
        entry.epoch++
        this.#publish(entry)
      }
    }
  }

  /** What to keep for reading offline. Patches are left out: they are not true yet. */
  dump(): Persisted {
    const out: Persisted = {}
    for (const [key, entry] of this.#entries) {
      if (entry.base !== undefined && entry.snapshot.at !== null) {
        out[key] = { data: entry.base, at: entry.snapshot.at }
      }
    }
    return out
  }

  restore(saved: Persisted) {
    for (const [key, { data, at }] of Object.entries(saved)) {
      const entry = this.#entry(key)
      entry.base = data
      entry.stale = true
      this.#publish(entry, { at })
    }
  }

  /** Forgets everything, for signing out. */
  clear() {
    this.#session++
    this.#queues.clear()
    for (const entry of this.#entries.values()) {
      entry.base = undefined
      entry.patches = []
      entry.epoch++
      entry.stale = true
      entry.again = false
      entry.inFlight = null
      this.#publish(entry, { error: null, loading: false, at: null })
    }
  }
}
