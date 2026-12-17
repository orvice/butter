// Regenerates the PWA PNG icons in public/icons from the Butter brand mark
// (public/md-theme/logo_b.svg). Needs the Chromium that Playwright installs:
//   npx playwright install chromium && node scripts/generate-pwa-icons.mjs
import { mkdir, readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from '@playwright/test'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const outDir = path.join(root, 'public/icons')

const logo = await readFile(path.join(root, 'public/md-theme/logo_b.svg'), 'utf8')
const glyph = logo.match(/<path[\s\S]*?\/>/)[0]
const defs = logo.match(/<defs>[\s\S]*?<\/defs>/)[0]

// The mark lives in a 28x28 box with the "B" centred. `scale` enlarges the
// glyph around the centre; `shape` is the blue backdrop.
function svg({ shape, scale }) {
  const backdrop =
    shape === 'circle'
      ? '<circle cx="14" cy="14" r="14" fill="#2B658B"/>'
      : '<rect width="28" height="28" fill="#2B658B"/>'
  return `<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 28 28">${backdrop}<g transform="translate(14 14) scale(${scale}) translate(-14 -14)">${glyph}</g>${defs}</svg>`
}

const icons = [
  // purpose "any": the round brand mark on a transparent canvas.
  { file: 'icon-192.png', size: 192, shape: 'circle', scale: 1.15 },
  { file: 'icon-512.png', size: 512, shape: 'circle', scale: 1.15 },
  // purpose "maskable": full-bleed, glyph inside the 80% safe zone.
  { file: 'icon-maskable-512.png', size: 512, shape: 'square', scale: 1.7 },
  // iOS "Add to Home Screen": opaque square, iOS applies its own mask.
  { file: 'apple-touch-icon.png', size: 180, shape: 'square', scale: 1.7 },
]

await mkdir(outDir, { recursive: true })
const browser = await chromium.launch()
try {
  for (const icon of icons) {
    const page = await browser.newPage({
      viewport: { width: icon.size, height: icon.size },
    })
    await page.setContent(
      `<style>html,body{margin:0;background:transparent}svg{display:block;width:${icon.size}px;height:${icon.size}px}</style>${svg(icon)}`
    )
    const png = await page.screenshot({ omitBackground: true })
    await writeFile(path.join(outDir, icon.file), png)
    await page.close()
    console.log('wrote', icon.file)
  }
} finally {
  await browser.close()
}
