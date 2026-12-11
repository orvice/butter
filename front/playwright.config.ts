import { defineConfig } from '@playwright/test'

// Default off 5173 so a developer's Vite session does not block Playwright.
const port = Number(process.env.PLAYWRIGHT_PORT ?? 5199)

export default defineConfig({
  testDir: './e2e',
  timeout: 30000,
  use: {
    baseURL: `http://localhost:${port}`,
    headless: true,
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: `npm run dev -- --port ${port} --strictPort`,
    port,
    // Always start a dev server owned by this run — reusing port 5173 can attach to
    // another workspace's Vite instance and produce misleading failures.
    reuseExistingServer: false,
  },
})
