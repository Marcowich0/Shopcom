import { useSyncExternalStore } from 'react'

// The item whose labels are being chosen. Kept outside the screens, because a message on
// any of them can ask for it.

let item: number | null = null
const listeners = new Set<() => void>()

export function chooseLabels(itemId: number | null) {
  item = itemId
  for (const listener of listeners) listener()
}

export function useLabelling(): number | null {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => item,
  )
}
