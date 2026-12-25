import { useSyncExternalStore } from 'react'
import { addItem } from '../api/actions.ts'
import type { Item } from '../api/types.ts'

/** A link that is being read, or that could not be. Kept outside the screens, so leaving the list is fine. */
export type Adding = { id: number; url: string; error: Error | null }

let adding: Adding[] = []
let lastId = 0
const listeners = new Set<() => void>()

function publish(next: Adding[]) {
  adding = next
  for (const listener of listeners) listener()
}

export function dismissAdding(id: number) {
  publish(adding.filter((other) => other.id !== id))
}

export function clearAdding() {
  publish([])
}

/** Resolves to null when it failed. The failure stays in the list with its next steps. */
export async function addLink(url: string): Promise<{ item: Item; existed: boolean } | null> {
  if (adding.some((other) => other.url === url && !other.error)) return null
  const id = ++lastId
  publish([{ id, url, error: null }, ...adding.filter((other) => other.url !== url)])
  try {
    const added = await addItem({ url })
    dismissAdding(id)
    return added
  } catch (error) {
    publish(adding.map((other) => (other.id === id ? { ...other, error: error as Error } : other)))
    return null
  }
}

export function useAdding(): Adding[] {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => adding,
  )
}
