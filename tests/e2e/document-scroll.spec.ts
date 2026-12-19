import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { stubAgents, stubAuthDisabled, stubJson } from './helpers'

// The shell is exactly one viewport tall and only its panes scroll. An
// absolutely positioned descendant of <main> (every `sr-only`, e.g. the hidden
// data table under a chart) used to take the viewport as its containing block,
// escape the pane's overflow and stretch the document: the whole shell then
// scrolled away and left an empty band below the status bar.

// Thirty days of cost: the chart's hidden data table is ~1000px tall, so it
// reaches below the fold at every window size the app runs in.
const BY_DAY = Array.from({ length: 30 }, (_, i) => ({
  day: `2026-10-${String(i + 1).padStart(2, '0')}`,
  model: 'claude-sonnet-5',
  costUsd: i + 1,
}))

async function documentOverflow(page: Page): Promise<{ x: number, y: number }> {
  return page.evaluate(() => {
    const doc = document.scrollingElement!
    return { x: doc.scrollWidth - window.innerWidth, y: doc.scrollHeight - window.innerHeight }
  })
}

for (const viewport of [{ width: 1560, height: 1050 }, { width: 1440, height: 900 }, { width: 1000, height: 700 }, { width: 390, height: 844 }]) {
  test.describe(`document never scrolls at ${viewport.width}x${viewport.height}`, () => {
    test.use({ viewport })

    test.beforeEach(async ({ page }) => {
      await stubAuthDisabled(page)
      await stubAgents(page)
      await stubJson(page, '/api/insights/summary', {
        from: '2026-10-01',
        to: '2026-10-30',
        current: { costUsd: 465, agentMs: 600_000, tokens: 1500, sessions: 1, estimated: 0, legacy: 0 },
        previous: null,
      })
      await stubJson(page, '/api/insights/projects', [])
      await stubJson(page, '/api/insights/sessions', { rows: [], total: 0, limit: 5, offset: 0 })
      await stubJson(page, '/api/cost/summary', {
        byModel: [],
        byProject: [],
        byDay: BY_DAY,
        byWeek: [],
        totalUsd: 465,
        totalInputTokens: 0,
        totalOutputTokens: 0,
        from: '2026-10-01',
        to: '2026-10-30',
        updatedAt: new Date().toISOString(),
      })
      await stubJson(page, '/api/eval/metrics', [])
      await stubJson(page, '/api/eval/drift', [])
      await page.goto('/')
      await page.waitForSelector('[aria-label="Primary"]')
    })

    test('on the Zentrale', async ({ page }) => {
      expect(await documentOverflow(page)).toEqual({ x: 0, y: 0 })
    })

    test('on Insights with a chart below the fold', async ({ page }) => {
      await page.getByTestId('nav-item-insights').click()
      await expect(page.getByTestId('day-bar')).toHaveCount(BY_DAY.length)
      expect(await documentOverflow(page)).toEqual({ x: 0, y: 0 })
    })

    test('with the Kontor session dock open', async ({ page }) => {
      await page.getByTestId('topbar-dock').click()
      await expect(page.getByTestId('kontor-dock')).toBeVisible()
      expect(await documentOverflow(page)).toEqual({ x: 0, y: 0 })
    })

    test('with the settings dialog open', async ({ page }) => {
      await page.getByTestId('footer-settings').click()
      await expect(page.getByRole('dialog')).toBeVisible()
      expect(await documentOverflow(page)).toEqual({ x: 0, y: 0 })
    })
  })
}

test.describe('a stored sidebar pin on a phone', () => {
  test.use({ viewport: { width: 390, height: 844 } })

  test('keeps the 56px rail and the document still', async ({ page }) => {
    await stubAuthDisabled(page)
    await stubAgents(page)
    await page.addInitScript(() => localStorage.setItem('agent-sidebar-pinned', 'true'))
    await page.goto('/')
    await page.waitForSelector('[aria-label="Primary"]')
    await page.mouse.move(300, 400)
    // The nav animates its width, so wait for it to settle.
    await expect.poll(() => page.getByRole('navigation', { name: 'Primary' }).evaluate(el => el.getBoundingClientRect().width)).toBe(56)
    expect(await documentOverflow(page)).toEqual({ x: 0, y: 0 })
  })
})
