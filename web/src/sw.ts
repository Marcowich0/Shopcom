// The service worker. It keeps the app itself, so Shopcom opens without a network, and the
// product pictures. It never keeps answers from the API: the app does that, and forgets
// them when signing out (see src/api/cache.ts).

declare const self: ServiceWorkerGlobalScope

/** Filled in by the build: every file of this version. */
declare const __APP_FILES__: string[]
declare const __APP_VERSION__: string

const files = __APP_FILES__
const app = `shopcom-app-${__APP_VERSION__}`
const images = 'shopcom-images'
const maxImages = 300

self.addEventListener('install', (event) => {
  // `reload` skips the browser's own cache, so a version is never a mix of old and new.
  const requests = files.map((file) => new Request(file, { cache: 'reload', credentials: 'same-origin' }))
  event.waitUntil(caches.open(app).then((cache) => cache.addAll(requests)))
  // It then waits until Marc asks for the new version, or every Shopcom tab is closed.
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    (async () => {
      for (const name of await caches.keys()) {
        if (name.startsWith('shopcom-app-') && name !== app) await caches.delete(name)
      }
      await self.clients.claim()
    })(),
  )
})

self.addEventListener('message', (event) => {
  if (event.data === 'use-new-version') void self.skipWaiting()
})

self.addEventListener('fetch', (event) => {
  const { request } = event
  const url = new URL(request.url)
  if (request.method !== 'GET' || url.origin !== self.location.origin) return

  if (request.mode === 'navigate') {
    // Paths such as /cdn-cgi/ belong to Cloudflare, not to the app.
    if (!url.pathname.startsWith('/cdn-cgi/') && !url.pathname.startsWith('/api/')) {
      event.respondWith(page(request))
    }
  } else if (url.pathname.startsWith('/api/images/')) {
    event.respondWith(image(event))
  } else if (files.includes(url.pathname)) {
    event.respondWith(appFile(request, url.pathname))
  }
})

/**
 * Asks the network first, so an expired Cloudflare Access sign-in leads to its sign-in page
 * and a new version is noticed. Without an answer in time, the kept app opens.
 */
async function page(request: Request): Promise<Response> {
  const kept = async () => (await caches.open(app)).match('/')
  const slow = new Promise<null>((resolve) => setTimeout(resolve, 4000, null))
  const network = fetch(request)
  try {
    const response = await Promise.race([network, slow])
    if (response && response.status < 500) return response
    return (await kept()) ?? (await network)
  } catch {
    return (await kept()) ?? Response.error()
  }
}

async function appFile(request: Request, path: string): Promise<Response> {
  return (await (await caches.open(app)).match(path)) ?? fetch(request)
}

async function image(event: FetchEvent): Promise<Response> {
  const cache = await caches.open(images)
  const kept = await cache.match(event.request)
  if (kept) return kept
  const response = await fetch(event.request)
  if (response.ok && response.type === 'basic') {
    const copy = response.clone()
    event.waitUntil(
      (async () => {
        // Signing out deletes the whole cache. Don't bring it back with a late picture.
        if (!(await caches.has(images))) return
        await cache.put(event.request, copy)
        const keys = await cache.keys()
        for (const old of keys.slice(0, Math.max(0, keys.length - maxImages))) await cache.delete(old)
      })(),
    )
  }
  return response
}

export {}
