/* Butter Dashboard service worker.
 *
 * Scope: public static assets only, plus an offline fallback page for page
 * navigations. It never caches HTML app shells, auth state, API responses or
 * chat content: everything that is not on the allow-list below goes straight to
 * the network untouched, so online sign-in, RPCs and AG-UI streams behave the
 * same with or without the worker.
 */
const CACHE_PREFIX = 'butter-static-'
const CACHE_NAME = CACHE_PREFIX + 'v1'
const OFFLINE_URL = '/offline.html'
const PRECACHE_URLS = [
  OFFLINE_URL,
  '/manifest.webmanifest',
  '/favicon.svg',
  '/icons/icon-192.png',
  '/icons/icon-512.png',
  '/icons/icon-maskable-512.png',
  '/icons/apple-touch-icon.png',
]

// Same-origin paths whose responses are public, static and safe to cache.
const IMMUTABLE_PREFIXES = ['/assets/'] // content-hashed by Vite
const STATIC_PREFIXES = ['/icons/', '/md-theme/']
const STATIC_PATHS = ['/favicon.svg', '/icons.svg', '/manifest.webmanifest']

// Never handled by the worker, even for navigations (API, health, OAuth hops).
const BYPASS_PREFIXES = ['/api/', '/ping', '/healthz']

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(CACHE_NAME)
      .then((cache) =>
        cache.addAll(PRECACHE_URLS.map((url) => new Request(url, { cache: 'reload' })))
      )
      .then(() => self.skipWaiting())
  )
})

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) =>
        Promise.all(
          names
            .filter((name) => name.startsWith(CACHE_PREFIX) && name !== CACHE_NAME)
            .map((name) => caches.delete(name))
        )
      )
      .then(() => self.clients.claim())
  )
})

function startsWithAny(pathname, prefixes) {
  return prefixes.some((prefix) => pathname.startsWith(prefix))
}

function isCacheable(response) {
  if (!response || response.status !== 200 || response.type !== 'basic') {
    return false
  }
  const cacheControl = response.headers.get('Cache-Control') || ''
  return !/no-store|private/i.test(cacheControl) && !response.headers.has('Set-Cookie')
}

// Hashed bundles pile up across deploys; keep only the newest entries.
const MAX_HASHED_ENTRIES = 150

async function trimHashedAssets(cache) {
  const keys = (await cache.keys()).filter((key) =>
    startsWithAny(new URL(key.url).pathname, IMMUTABLE_PREFIXES)
  )
  // keys() is in insertion order, so the oldest entries come first.
  await Promise.all(
    keys.slice(0, Math.max(0, keys.length - MAX_HASHED_ENTRIES)).map((key) => cache.delete(key))
  )
}

async function cacheFirst(event) {
  const request = event.request
  const cache = await caches.open(CACHE_NAME)
  const cached = await cache.match(request)
  if (cached) return cached
  const response = await fetch(request)
  if (isCacheable(response)) {
    event.waitUntil(
      cache
        .put(request, response.clone())
        .then(() => trimHashedAssets(cache))
        .catch(() => undefined)
    )
  }
  return response
}

async function staleWhileRevalidate(event) {
  const request = event.request
  const cache = await caches.open(CACHE_NAME)
  const cached = await cache.match(request)
  const refresh = fetch(request).then(async (response) => {
    if (isCacheable(response)) await cache.put(request, response.clone())
    return response
  })
  if (!cached) return refresh
  event.waitUntil(refresh.catch(() => undefined))
  return cached
}

self.addEventListener('fetch', (event) => {
  const request = event.request
  if (request.method !== 'GET') return

  const url = new URL(request.url)
  if (url.origin !== self.location.origin) return
  if (startsWithAny(url.pathname, BYPASS_PREFIXES)) return

  if (request.mode === 'navigate') {
    // Always hit the network so sign-in and deploys are never stale; only a
    // failed fetch (offline) falls back to the cached offline page.
    event.respondWith(
      fetch(request).catch(async () => {
        const cache = await caches.open(CACHE_NAME)
        return (await cache.match(OFFLINE_URL)) || Response.error()
      })
    )
    return
  }

  // Credentialed or partial requests are not public static fetches.
  if (request.headers.has('Authorization') || request.headers.has('Range')) return

  if (startsWithAny(url.pathname, IMMUTABLE_PREFIXES)) {
    event.respondWith(cacheFirst(event))
  } else if (
    STATIC_PATHS.includes(url.pathname) ||
    startsWithAny(url.pathname, STATIC_PREFIXES)
  ) {
    event.respondWith(staleWhileRevalidate(event))
  }
})
