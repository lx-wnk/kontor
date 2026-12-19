import { expect, test } from '@playwright/test'
import { openListboxOptions, selectListboxOption, stubAgents, stubEmptyStream, stubJson } from './helpers'

// ---------------------------------------------------------------------------
// Helpers — mirrored from shell.spec.ts
// ---------------------------------------------------------------------------

/**
 * Clear localStorage keys that useSidebar and useStatusBar read on module
 * initialisation so each test starts from a clean reactive state. Also pins
 * the landing view to the fleet — the Zentrale is the default landing view
 * (see the 'landing view' describe below), but this suite exercises the
 * dashboard the Fleet view renders, not the default.
 */
async function clearShellStorage(page: import('@playwright/test').Page) {
  await page.addInitScript(() => {
    localStorage.removeItem('agent-sidebar-pinned')
    localStorage.removeItem('agent-statusbar-collapsed')
    localStorage.setItem('agent-active-view', 'fleet')
  })
}

/**
 * Mock /api/me so the app does not redirect to the LoginPage when the Go
 * backend is not running.  Returns authEnabled:false (no login required).
 */
async function stubAuthDisabled(page: import('@playwright/test').Page) {
  await page.route('/api/me', route => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({ user: null, isAdmin: true, authEnabled: false }),
  }))
}

// ---------------------------------------------------------------------------
// Dashboard view
// ---------------------------------------------------------------------------

test.describe('fleet view', () => {
  test.beforeEach(async ({ page }) => {
    await clearShellStorage(page)
    await stubAuthDisabled(page)
    await stubAgents(page)
    await page.goto('/')
    await page.waitForSelector('[aria-label="Primary"]', { timeout: 10000 })
  })

  // -------------------------------------------------------------------------
  // Default view
  // -------------------------------------------------------------------------
  test('the dashboard renders under the Fleet heading', async ({ page }) => {
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Fleet')
    await expect(page.getByTestId('fleet-view')).toBeVisible()
  })

  // -------------------------------------------------------------------------
  // Filter chips
  // -------------------------------------------------------------------------
  test('the chips filter the one list by where a session runs', async ({ page }) => {
    const chips = page.getByRole('group', { name: 'Filter sessions' })
    for (const label of ['All', 'Needs you', 'This Mac', 'Remote control', 'Cloud'])
      await expect(chips.getByRole('button', { name: new RegExp(`^${label}`) })).toBeVisible()
    await expect(chips.getByRole('button', { name: /^All/ })).toHaveAttribute('aria-pressed', 'true')
    await chips.getByRole('button', { name: /^Cloud/ }).click()
    await expect(chips.getByRole('button', { name: /^Cloud/ })).toHaveAttribute('aria-pressed', 'true')
    await expect(page.getByTestId('fleet-cloud-notice')).toBeVisible()
  })

  // -------------------------------------------------------------------------
  // Spawner filter
  // -------------------------------------------------------------------------
  // The spawner filter lives in the toolbar's View options menu and lists every
  // configured spawner, not just Claude.
  test('spawner filter select lists spawners and updates its value', async ({ page }) => {
    await page.route('/api/spawners', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify([
        {
          id: 'claude-code',
          name: 'Claude Code',
          slug: 'claude-code',
          command: 'claude',
          args: [],
          env: {},
          adapterType: 'claude',
          adapterConfig: {},
          builtIn: true,
          isDefault: true,
          createdAt: '2026-01-01T00:00:00Z',
          updatedAt: '2026-01-01T00:00:00Z',
        },
      ]),
    }))
    await page.reload()
    await page.waitForSelector('[aria-label="Primary"]', { timeout: 10000 })

    await page.getByRole('button', { name: 'View options' }).click()
    const trigger = page.getByTestId('select-spawner')
    // AppSelect is a <button>, not a <select> — there is no `value`, so assert
    // the visible label of the currently selected option instead (aria-label
    // is a static "Filter by spawner" here, so accessible-name doesn't track
    // the selection; toContainText reads the rendered label text directly).
    await expect(trigger).toContainText('All spawners')
    const listbox = await openListboxOptions(page, trigger)
    await expect(listbox.getByRole('option')).toHaveCount(2)
    await selectListboxOption(page, trigger, 'Claude Code')
    await expect(trigger).toContainText('Claude Code')
  })

  // -------------------------------------------------------------------------
  // Agent content area / empty state
  // -------------------------------------------------------------------------
  test('the fleet list or its empty state is present', async ({ page }) => {
    await expect(page.getByTestId('fleet-list')).toBeVisible()
    await expect(page.getByTestId('fleet-row').or(page.getByTestId('empty-state')).first()).toBeVisible({ timeout: 8000 })
  })
})

// ---------------------------------------------------------------------------
// Cloud and Remote Control sessions share the list with local agents
// ---------------------------------------------------------------------------

test.describe('fleet cloud rows', () => {
  test('claude.ai sessions join the list, labelled by where they run', async ({ page }) => {
    await clearShellStorage(page)
    await stubAuthDisabled(page)
    await stubAgents(page)
    await stubJson(page, '/api/cloud-sessions', [])
    await stubEmptyStream(page, '/api/cloud-sessions/stream')
    await stubJson(page, '/api/cloud-accounts', [{ configDir: '/home/me/.claude-work', spawners: [{ id: 'sp1', name: 'Claude Code' }], auth: null, ready: true, loginHint: '' }])
    const remote = (id: string, title: string, environmentKind: string) => ({
      id,
      url: `https://claude.ai/code/${id}`,
      title,
      status: 'running',
      environmentKind,
      connectionStatus: '',
      lifecycleStatus: 'active',
      workerStatus: '',
      origin: '',
      repository: 'lx-wnk/kontor',
      branch: 'main',
      model: '',
      lastEventAt: '2026-12-18T10:00:00Z',
      updatedAt: '2026-12-18T10:00:00Z',
      createdAt: '2026-12-18T09:00:00Z',
      unread: false,
      pinned: false,
    })
    await stubJson(page, '/api/cloud-accounts/sessions', [{ configDir: '/home/me/.claude-work', more: false, sessions: [remote('session_rc1', 'Phone session', 'bridge'), remote('session_cl1', 'Cloud run', 'anthropic_cloud')] }])
    await page.goto('/')

    await expect(page.getByTestId('fleet-row')).toHaveCount(2)
    await expect(page.getByTestId('fleet-chip-remote')).toContainText('1')
    await expect(page.getByTestId('fleet-chip-cloud')).toContainText('1')

    await page.getByTestId('fleet-chip-remote').click()
    await expect(page.getByTestId('fleet-row')).toHaveCount(1)
    await expect(page.getByTestId('fleet-row-where')).toHaveText('Remote control')

    await page.getByTestId('fleet-chip-cloud').click()
    await page.getByTestId('fleet-row-open').click()
    await expect(page.getByTestId('fleet-detail-open-cloud')).toHaveAttribute('href', 'https://claude.ai/code/session_cl1')
  })
})

// ---------------------------------------------------------------------------
// Landing view — deliberately does not call clearShellStorage, so a first
// visit with no stored 'agent-active-view' exercises the real default.
// ---------------------------------------------------------------------------

test.describe('landing view', () => {
  test('the Zentrale is the default view on a first visit', async ({ page }) => {
    await stubAuthDisabled(page)
    await stubAgents(page)
    await page.goto('/')
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Zentrale')
    await expect(page.getByTestId('zentrale-view')).toBeVisible()
  })

  // Fleet replaced Dashboard and Cloud sessions; a stored old view lands on it once.
  for (const old of ['dashboard', 'cloud']) {
    test(`a stored ${old} view opens the Fleet`, async ({ page }) => {
      await stubAuthDisabled(page)
      await stubAgents(page)
      await page.goto('/')
      await page.evaluate(v => localStorage.setItem('agent-active-view', v), old)
      await page.reload()
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('Fleet')
      expect(await page.evaluate(() => localStorage.getItem('agent-active-view'))).toBe('fleet')
    })
  }
})
