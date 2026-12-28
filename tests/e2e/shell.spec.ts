import { expect, test } from '@playwright/test'
import { stubAgents } from './helpers'

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

/**
 * Clear localStorage keys that useSidebar and useStatusBar read on module
 * initialisation. Without this, a previous test's pinned/collapsed state
 * leaks into the next test because the composables are module-level singletons
 * whose initial `ref` values are read from localStorage at import time.
 * Clearing before navigation ensures a clean reactive state when the page loads.
 */
async function clearShellStorage(page: import('@playwright/test').Page) {
  // addInitScript runs before the page executes any script, so the composables
  // read a clean localStorage on every test run.
  await page.addInitScript(() => {
    localStorage.removeItem('agent-sidebar-pinned')
    localStorage.removeItem('agent-statusbar-collapsed')
  })
}

/**
 * Mock /api/me so the app does not redirect to the LoginPage when the Go
 * backend is not running.  Returns authEnabled:false, which is also the
 * default standalone value (no login required).
 */
async function stubAuthDisabled(page: import('@playwright/test').Page) {
  await page.route('/api/me', route => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({ user: null, isAdmin: true, authEnabled: false }),
  }))
}

// ---------------------------------------------------------------------------
// App shell
// ---------------------------------------------------------------------------

test.describe('app shell', () => {
  test.beforeEach(async ({ page }) => {
    await clearShellStorage(page)
    await stubAuthDisabled(page)
    await stubAgents(page)
    await page.goto('/')
    // Wait for the shell to mount (the Primary nav must be in the DOM).
    await page.waitForSelector('[aria-label="Primary"]', { timeout: 10000 })
  })

  // -------------------------------------------------------------------------
  // Sidebar nav switches view
  // -------------------------------------------------------------------------
  test('sidebar nav switches the active view', async ({ page }) => {
    await page
      .getByRole('navigation', { name: 'Primary' })
      .getByRole('button', { name: 'Pipeline' })
      .click()
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Pipeline')
  })

  // -------------------------------------------------------------------------
  // Ctrl+B / Cmd+B toggles sidebar pin
  // -------------------------------------------------------------------------
  test('Ctrl+B toggles the sidebar pin', async ({ page }) => {
    const pin = page.getByTestId('sidebar-pin')
    // localStorage was cleared → sidebar starts unpinned
    await expect(pin).toHaveAttribute('aria-expanded', 'false')
    await page.keyboard.press('Control+b')
    await expect(pin).toHaveAttribute('aria-expanded', 'true')
    // Toggle back
    await page.keyboard.press('Control+b')
    await expect(pin).toHaveAttribute('aria-expanded', 'false')
  })

  // -------------------------------------------------------------------------
  // Topbar: Search, the Kontor session dock, one primary action per page
  // -------------------------------------------------------------------------
  test('Ctrl+, opens the settings, and in the app Ctrl+digit switches the page', async ({ page }) => {
    await page.keyboard.press('Control+,')
    await expect(page.getByRole('heading', { name: 'Settings', exact: true })).toBeVisible()
    await page.getByTestId('nav-item-zentrale').click()
    await expect(page.getByRole('heading', { name: 'Settings', exact: true })).toHaveCount(0)

    await page.keyboard.press('Control+2')
    await expect(page.getByTestId('nav-item-fleet')).not.toHaveAttribute('aria-current', 'page')
    await page.goto('/?shell=desktop')
    await page.getByTestId('topbar-search').waitFor()
    await page.keyboard.press('Control+2')
    await expect(page.getByTestId('nav-item-fleet')).toHaveAttribute('aria-current', 'page')
    await page.keyboard.press('Control+9')
    await expect(page.getByTestId('nav-page-zentrale')).toHaveAttribute('aria-current', 'page')
  })

  test('the topbar Search button and Ctrl+K open the command palette, ready to type', async ({ page }) => {
    const field = page.getByPlaceholder('Search pages, actions, tasks and agents…')
    await page.getByTestId('topbar-search').click()
    await expect(field).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(field).toHaveCount(0)
    await page.keyboard.press('Control+k')
    await expect(field).toBeFocused()
  })

  test('Ctrl+J and the topbar button toggle the Kontor session dock, but not while typing elsewhere', async ({ page }) => {
    const toggle = page.getByTestId('topbar-dock')
    await expect(page.getByTestId('kontor-dock')).toHaveCount(0)
    await page.keyboard.press('Control+j')
    await expect(page.getByTestId('kontor-dock')).toBeVisible()
    await expect(toggle).toHaveAttribute('aria-pressed', 'true')
    // The dock focuses its own field; Ctrl+J from there still closes it and focus returns to the toggle.
    await expect(page.getByTestId('kontor-dock').locator('textarea')).toBeFocused()
    await page.keyboard.press('Control+j')
    await expect(page.getByTestId('kontor-dock')).toHaveCount(0)
    await expect(toggle).toBeFocused()

    await toggle.click()
    await expect(page.getByTestId('kontor-dock')).toBeVisible()
    await toggle.click()
    await expect(page.getByTestId('kontor-dock')).toHaveCount(0)
    await expect(toggle).toHaveAttribute('aria-pressed', 'false')

    await page.keyboard.press('Control+k')
    await page.getByPlaceholder('Search pages, actions, tasks and agents…').press('Control+j')
    await expect(page.getByTestId('kontor-dock')).toHaveCount(0)
  })

  test('each page shows its own primary action, or none', async ({ page }) => {
    const nav = page.getByRole('navigation', { name: 'Primary' })
    const primary = page.getByTestId('topbar-primary')
    await expect(primary).toHaveText('New agent')
    await nav.getByTestId('nav-item-pipeline').click()
    await expect(primary).toHaveText('New task')
    await nav.getByTestId('nav-item-github').click()
    await expect(primary).toHaveCount(0)
    await nav.getByTestId('nav-item-fleet').click()
    await primary.click()
    await expect(page.getByRole('dialog')).toBeVisible()
  })

  test('History opens as a page from the sidebar footer', async ({ page }) => {
    await page.getByTestId('footer-sessions').click()
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('History')
    await expect(page.getByTestId('history-view')).toBeVisible()
    await expect(page.getByTestId('footer-sessions')).toHaveAttribute('aria-current', 'page')
  })

  // -------------------------------------------------------------------------
  // Status bar segment expands a detail panel
  // -------------------------------------------------------------------------
  test('status bar segment expands a detail panel', async ({ page }) => {
    // seg-cost is always rendered regardless of live system metrics; clicking it
    // opens panel-cost unconditionally (no v-if on metrics data inside that panel).
    await page.getByTestId('seg-cost').click()
    await expect(page.getByTestId('panel-cost')).toBeVisible()
  })

  // -------------------------------------------------------------------------
  // Status bar collapses to a corner tab
  // -------------------------------------------------------------------------
  test('status bar collapses to a corner tab', async ({ page }) => {
    // localStorage cleared → statusbar starts expanded; collapse button is visible
    await page.getByTestId('statusbar-collapse').click()
    await expect(page.getByTestId('statusbar-tab')).toBeVisible()
    // The main status bar row must be gone
    await expect(page.getByTestId('statusbar-collapse')).not.toBeVisible()
  })
})
