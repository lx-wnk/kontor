// Renders every app icon from public/icon.svg (the one source): the PWA and touch icons, the
// favicon, and the macOS app icon wails turns into the bundle's .icns. Run `pnpm icons` after
// changing the SVG and commit the PNGs.
import { Buffer } from 'node:buffer'
import { readFileSync } from 'node:fs'
import { chromium } from '@playwright/test'

const svg = readFileSync('public/icon.svg', 'utf8')
const square = size => `<img src="data:image/svg+xml;base64,${Buffer.from(svg).toString('base64')}" width="${size}" height="${size}" style="display:block">`

// Full-bleed squares: browsers, iOS and Android launchers apply their own mask. The ring and the
// warehouse stay inside the 80% circle the maskable icon spec keeps safe.
const flat = [
  ['public/icon-512.png', 512],
  ['public/icon-192.png', 192],
  ['public/apple-touch-icon.png', 180],
  // A PNG under the .ico name, as before: every current browser reads it.
  ['public/favicon.ico', 32],
]

const browser = await chromium.launch()
const page = await browser.newPage()
for (const [out, size] of flat) {
  await page.setViewportSize({ width: size, height: size })
  await page.setContent(`<body style="margin:0">${square(size)}</body>`)
  await page.screenshot({ path: out, type: 'png', clip: { x: 0, y: 0, width: size, height: size } })
}

// macOS: the 824px rounded body on a transparent 1024px canvas, as Apple's icon template lays it out.
await page.setViewportSize({ width: 1024, height: 1024 })
await page.setContent(`<body style="margin:0;background:transparent">
  <div style="position:absolute;left:100px;top:100px;width:824px;height:824px;border-radius:185px;overflow:hidden">${square(824)}</div></body>`)
await page.screenshot({ path: 'desktop/build/appicon.png', omitBackground: true, clip: { x: 0, y: 0, width: 1024, height: 1024 } })
await browser.close()
