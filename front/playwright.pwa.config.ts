import { defineConfig } from '@playwright/test'

// PWA checks need the production bundle (the service worker is not registered
// by the dev server), so they run against `vite preview` after `npm run build`.
const port = Number(process.env.PLAYWRIGHT_PORT ?? 4173)

export default defineConfig({
  testDir: './e2e',
  testMatch: /pwa\.spec\.ts/,
  timeout: 30000,
  use: {
    baseURL: `http://localhost:${port}`,
    headless: true,
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: `npm run preview -- --port ${port} --strictPort`,
    port,
    reuseExistingServer: false,
  },
})
