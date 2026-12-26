type ToastAction = { label: string; run: () => void }

export type Toast = {
  id: number
  kind: 'info' | 'error'
  text: string
  action?: ToastAction
  /** A second thing to do, before `action`. */
  extra?: ToastAction
}

let toasts: Toast[] = []
let lastId = 0
const listeners = new Set<() => void>()

function publish(next: Toast[]) {
  toasts = next
  for (const listener of listeners) listener()
}

/** A short message at the bottom of the screen. The newest three are shown. */
export function toast(text: string, options: Partial<Pick<Toast, 'kind' | 'action' | 'extra'>> = {}) {
  const next = { id: ++lastId, kind: 'info' as const, text, ...options }
  publish([...toasts.filter((other) => other.text !== text), next].slice(-3))
}

export function toastError(error: unknown) {
  toast(error instanceof Error ? error.message : 'Something went wrong. Try again.', { kind: 'error' })
}

export function dismissToast(id: number) {
  publish(toasts.filter((other) => other.id !== id))
}

export function clearToasts() {
  if (toasts.length > 0) publish([])
}

export const toastStore = {
  subscribe(listener: () => void) {
    listeners.add(listener)
    return () => {
      listeners.delete(listener)
    }
  },
  get: () => toasts,
}

// While a dialog is open, the rest of the page can't be reached or read aloud, so the
// messages move into the dialog.
let dialogs = 0

export const openDialogs = {
  subscribe: toastStore.subscribe,
  get: () => dialogs,
  change(by: 1 | -1) {
    dialogs += by
    for (const listener of listeners) listener()
  },
}
