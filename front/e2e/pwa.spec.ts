import { expect, test, type Page } from '@playwright/test'

// Runs against the production build: `npm run build && npm run test:pwa`.

async function waitForController(page: Page) {
  await page.evaluate(() => navigator.serviceWorker.ready)
  // First load is not controlled yet; the worker claims clients on activate.
  await page.waitForFunction(() => !!navigator.serviceWorker.controller)
}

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
  await page.goto('/sign-in')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.reload()
  await waitForController(page)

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

test('shows the offline page for navigations and an in-app banner', async ({
  page,
  context,
}) => {
  await page.goto('/sign-in')
  await page.evaluate(() => navigator.serviceWorker.ready)
  await page.reload()
  await waitForController(page)

  // Offline while the app is open: the banner appears and goes away again.
  await context.setOffline(true)
  await expect(page.getByRole('status').filter({ hasText: 'You are offline' })).toBeVisible()
  await context.setOffline(false)
  await expect(page.getByRole('status').filter({ hasText: 'You are offline' })).toHaveCount(0)

  // Offline cold navigation: the worker answers with the offline page.
  await context.setOffline(true)
  await page.goto('/sign-in').catch(() => undefined)
  await expect(page.getByRole('heading', { name: 'You are offline' })).toBeVisible()
  await context.setOffline(false)
  await page.getByRole('button', { name: 'Retry' }).click()
  await expect(page.getByRole('heading', { name: 'You are offline' })).toHaveCount(0)
})
