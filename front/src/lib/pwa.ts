// Registers the PWA service worker (public/sw.js). It only caches public static
// assets and serves an offline page for failed navigations; see the header of
// sw.js for the exact scope. Skipped in dev so HMR is never intercepted.
export function registerServiceWorker() {
  if (!import.meta.env.PROD || !('serviceWorker' in navigator)) return

  window.addEventListener('load', () => {
    navigator.serviceWorker
      .register('/sw.js', { scope: '/' })
      .catch((error) => {
        // eslint-disable-next-line no-console
        console.warn('Service worker registration failed', error)
      })
  })
}
