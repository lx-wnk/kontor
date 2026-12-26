import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { NAV_ITEMS } from '../../src/utils/navConfig'

/**
 * Chromium opens at most six HTTP/1.1 connections per host, across all tabs.
 * A permanent stream holds one of them, so a view that opens several leaves no
 * room for ordinary requests: they wait forever and the page looks dead. The
 * streams stay unstubbed here on purpose — a stub closes at once and hides it.
 */
const ANSWER_MS = 1_000

async function probe(page: Page): Promise<number> {
  return page.evaluate(async (limit) => {
    const started = performance.now()
    try {
      const res = await fetch('/api/me', { signal: AbortSignal.timeout(limit), cache: 'no-store' })
      await res.text()
      return performance.now() - started
    }
    catch {
      return Infinity
    }
  }, ANSWER_MS)
}

// The pages' own requests and streams have to be under way before the probe means anything.
async function settle(page: Page): Promise<void> {
  await page.waitForTimeout(1_000)
}

async function open(page: Page): Promise<void> {
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Primary' }).waitFor()
}

async function probeEveryView(page: Page, label: string): Promise<string[]> {
  const blocked: string[] = []
  for (const view of [...NAV_ITEMS.map(i => `nav-item-${i.view}`), 'nav-page-zentrale']) {
    await page.getByTestId(view === 'nav-item-history' ? 'footer-sessions' : view).click()
    await settle(page)
    const ms = await probe(page)
    test.info().annotations.push({ type: label, description: `${view}: ${Number.isFinite(ms) ? `${Math.round(ms)} ms` : `no answer in ${ANSWER_MS} ms`}` })
    if (!Number.isFinite(ms))
      blocked.push(view)
  }
  return blocked
}

test.describe('permanent stream connections', () => {
  test('every view answers an ordinary request within a second', async ({ page }) => {
    await open(page)
    expect(await probeEveryView(page, 'one tab')).toEqual([])
  })

  test('hidden tabs release their stream, so any number of them can stay open', async ({ context }) => {
    // Headless Chromium reports every tab as visible.
    await context.addInitScript(() => {
      let hidden = false
      Object.defineProperty(document, 'hidden', { get: () => hidden })
      window.addEventListener('e2e-visibility', (e) => {
        hidden = (e as CustomEvent<boolean>).detail
        document.dispatchEvent(new Event('visibilitychange'))
      })
    })
    const setHidden = (page: Page, hidden: boolean) =>
      page.evaluate(h => window.dispatchEvent(new CustomEvent('e2e-visibility', { detail: h })), hidden)

    const pages: Page[] = []
    for (let i = 0; i < 7; i++) {
      const page = await context.newPage()
      pages.push(page)
      await open(page)
      expect(await probe(page), `tab ${i + 1}`).toBeLessThan(ANSWER_MS)
      await setHidden(page, true)
    }
    const reopened = pages[0].waitForResponse('**/api/stream')
    await setHidden(pages[0], false)
    expect((await reopened).status()).toBe(200)
  })

  test('a second and a third tab load, and all of them stay responsive', async ({ context }) => {
    const pages: Page[] = []
    for (let i = 0; i < 3; i++) {
      const page = await context.newPage()
      pages.push(page)
      await open(page)
      await page.getByTestId('nav-item-fleet').click()
      await settle(page)
    }
    for (const [i, page] of pages.entries())
      expect(await probe(page), `tab ${i + 1}`).toBeLessThan(ANSWER_MS)
  })
})
