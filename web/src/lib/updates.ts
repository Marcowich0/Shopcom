import { useSyncExternalStore } from 'react'

let waiting: ServiceWorker | null = null
let reloading = false
const listeners = new Set<() => void>()

function found(worker: ServiceWorker | null) {
  // Without a controller this is the first visit, and there is nothing to update from.
  if (!worker || !navigator.serviceWorker.controller) return
  waiting = worker
  for (const listener of listeners) listener()
}

/** Keeps the app on the device, and notices when the server has a newer version. */
export async function startUpdates() {
  if (!import.meta.env.PROD || !('serviceWorker' in navigator)) return
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (reloading) location.reload()
  })
  try {
    const registration = await navigator.serviceWorker.register('/sw.js')
    found(registration.waiting)
    registration.addEventListener('updatefound', () => {
      const next = registration.installing
      next?.addEventListener('statechange', () => {
        if (next.state === 'installed') found(next)
      })
    })
    // An installed app can stay open for days.
    const check = () => void registration.update().catch(() => {})
    setInterval(check, 60 * 60_000)
    document.addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'visible') check()
    })
  } catch {
    // Private windows may refuse. Shopcom works without it, only not offline.
  }
}

export function useUpdateReady(): boolean {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    () => waiting !== null,
  )
}

/** Only on request, so a half-typed form is never lost. */
export function updateNow() {
  // Another tab may have started it already. Then only this page is still the old one.
  if (waiting?.state !== 'installed') {
    location.reload()
    return
  }
  reloading = true
  waiting.postMessage('use-new-version')
}
