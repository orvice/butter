import { expect, test, type BrowserContext, type Page } from '@playwright/test'

// Runs against the production build: `npm run build && npm run test:pwa`.

async function waitForController(page: Page) {
  await page.evaluate(() => navigator.serviceWorker.ready)
  // First load is not controlled yet; the worker claims clients on activate.
  await page.waitForFunction(() => !!navigator.serviceWorker.controller)
}

async function openControlledSignIn(page: Page) {
  await page.goto('/sign-in')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.reload()
  await waitForController(page)
}

/** Goes offline and navigates, which the worker answers with the offline page. */
async function openOfflinePage(page: Page, context: BrowserContext) {
  await context.setOffline(true)
  await page.goto('/sign-in').catch(() => undefined)
  await expect(
    page.getByRole('heading', { name: 'You are offline' })
  ).toBeVisible()
}

const signInHeading = (page: Page) =>
  page.getByRole('heading', { name: 'Sign in to Butter' })

test('serves a valid web app manifest with icons', async ({ page, request }) => {
  await page.goto('/sign-in')
  const href = await page.locator('link[rel=manifest]').getAttribute('href')
  expect(href).toBe('/manifest.webmanifest')

  const res = await request.get(href!)
  expect(res.ok()).toBe(true)
  const manifest = await res.json()
  expect(manifest).toMatchObject({
    display: 'standalone',
    start_url: '/',
    scope: '/',
    name: 'Butter Dashboard',
  })

  const purposes = manifest.icons.map(
    (icon: { sizes: string; purpose: string }) => `${icon.sizes}:${icon.purpose}`
  )
  expect(purposes).toEqual(
    expect.arrayContaining(['192x192:any', '512x512:any', '512x512:maskable'])
  )
  for (const icon of manifest.icons) {
    const iconRes = await request.get(icon.src)
    expect(iconRes.ok()).toBe(true)
    expect(iconRes.headers()['content-type']).toContain('image/png')
  }

  await expect(page.locator('link[rel=apple-touch-icon]')).toHaveAttribute(
    'href',
    '/icons/apple-touch-icon.png'
  )
  const installErrors = await (
    await page.context().newCDPSession(page)
  ).send('Page.getInstallabilityErrors')
  expect(installErrors.installabilityErrors).toEqual([])
})

test('service worker caches only public static assets', async ({ page }) => {
  await page.route('**/api/**', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      headers: { 'Cache-Control': 'public, max-age=3600' },
      body: '{"secret":"chat"}',
    })
  )
  await openControlledSignIn(page)

  // An authenticated API call and a same-origin static fetch through the worker.
  await page.evaluate(async () => {
    await fetch('/api/agents.v1.AgentService/ListAgents', {
      method: 'POST',
      headers: { Authorization: 'Bearer test-token' },
      body: '{}',
    })
    await fetch('/api/auth/me', { headers: { Authorization: 'Bearer test-token' } })
    await fetch('/favicon.svg')
  })

  const cached = await page.evaluate(async () => {
    const urls: string[] = []
    for (const name of await caches.keys()) {
      const cache = await caches.open(name)
      for (const req of await cache.keys()) urls.push(new URL(req.url).pathname)
    }
    return urls.sort()
  })

  expect(cached).toContain('/offline.html')
  expect(cached).toContain('/favicon.svg')
  expect(cached.some((p) => p.startsWith('/assets/'))).toBe(true)
  expect(cached.some((p) => p.startsWith('/api/'))).toBe(false)
  expect(cached).not.toContain('/')
  expect(cached).not.toContain('/index.html')
  expect(cached).not.toContain('/sign-in')
})

test('shows an in-app banner while offline', async ({ page, context }) => {
  await openControlledSignIn(page)
  const banner = page.getByRole('status').filter({ hasText: 'You are offline' })

  await context.setOffline(true)
  await expect(banner).toBeVisible()
  await context.setOffline(false)
  await expect(banner).toHaveCount(0)
})

// The offline page has two ways back: it reloads itself on `online`, and it has
// a Retry button. Whether and when the browser sends `online` after
// `setOffline(false)` differs between Chromium versions (151 never does on this
// page, 156 does at once), so each test decides about the event itself.

test('answers an offline navigation with a page whose Retry goes back', async ({
  page,
  context,
}) => {
  await openControlledSignIn(page)
  // Keep `online` from the page, so that only the button can bring it back.
  // Listeners run in the order they were added, so this one has to be first.
  await page.addInitScript(() =>
    window.addEventListener('online', (e) => e.stopImmediatePropagation())
  )
  await openOfflinePage(page, context)

  await context.setOffline(false)
  await page.getByRole('button', { name: 'Retry' }).click()
  await expect(signInHeading(page)).toBeVisible()
})

test('leaves the offline page by itself when the connection is back', async ({
  page,
  context,
}) => {
  await openControlledSignIn(page)
  await openOfflinePage(page, context)

  await context.setOffline(false)
  // A reload may interrupt the call, or come before the worker is online too.
  await expect(async () => {
    await page.evaluate(() => window.dispatchEvent(new Event('online')))
    await expect(signInHeading(page)).toBeVisible({ timeout: 1000 })
  }).toPass()
})
