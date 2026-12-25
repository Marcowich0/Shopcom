import { useSyncExternalStore } from 'react'

/** Chrome's own offer to install the app. Not in the standard types, as only Chromium has it. */
type InstallEvent = Event & { prompt: () => Promise<{ outcome: 'accepted' | 'dismissed' }> }

let offer: InstallEvent | null = null
const listeners = new Set<() => void>()
const publish = (next: InstallEvent | null) => {
  offer = next
  for (const listener of listeners) listener()
}

/** The browser makes the offer early, long before Settings is opened, so it is kept. */
export function watchInstall() {
  addEventListener('beforeinstallprompt', (event) => {
    event.preventDefault()
    publish(event as InstallEvent)
  })
  addEventListener('appinstalled', () => publish(null))
}

export function useInstall(): (() => void) | null {
  const current = useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => offer,
  )
  if (!current) return null
  return () => {
    publish(null)
    void current.prompt()
  }
}

export const isInstalled = () => matchMedia('(display-mode: standalone)').matches
