import { expect, test } from '@playwright/test'
import { selectListboxOption, stubAuthDisabled, stubEmptyStream, stubJson } from './helpers'

function apiKeyFixture() {
  return {
    id: 'key-1',
    name: 'CI pipeline key',
    scopes: ['tasks:read', 'tasks:write', 'pipeline:control'],
    active: true,
    userId: null,
    createdAt: new Date().toISOString(),
    lastUsedAt: null,
  }
}

function spawnerFixture() {
  return {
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
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
  }
}

function pipelineConfigFixture() {
  return {
    maxParallelOrchestrators: 4,
    stageTimeoutSeconds: 1800,
    maxAutoRetries: 3,
    retryBackoffSeconds: 30,
    stageModels: {
      implementation: 'claude-sonnet-4-5',
      self_review: 'claude-sonnet-4-5',
      finalization: 'claude-haiku-4-5',
    },
    stageSpawners: {
      implementation: 'claude-code',
      self_review: 'claude-code',
      finalization: 'claude-code',
    },
  }
}

async function openSettings(page: import('@playwright/test').Page) {
  await page.goto('/')
  await page.getByTestId('footer-settings').click()
  await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible()
}

/** The dashboard's own sidebar has nav items too, so scope to the dialog's own <nav>. */
function settingsSectionNav(page: import('@playwright/test').Page) {
  return page.getByRole('navigation', { name: 'Settings sections' })
}

test.describe('Settings dialog', () => {
  test.beforeEach(async ({ page }) => {
    await stubAuthDisabled(page)
    await stubJson(page, '/api/agents', [])
    await stubEmptyStream(page, '/api/agents/stream')
    await stubJson(page, '/api/config', { mcpServerName: 'agent-dashboard', mcpEndpoint: '/api/mcp' })
    await stubJson(page, '/api/spawners', [spawnerFixture()])
  })

  test('create API key flow reveals the token and the claude mcp add CLI command', async ({ page }) => {
    let posted: unknown = null
    await page.route('/api/settings/api-keys', async (route) => {
      if (route.request().method() !== 'POST') {
        await route.fulfill({ status: 200, contentType: 'application/json', body: '[]' })
        return
      }
      posted = route.request().postDataJSON()
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ key: apiKeyFixture(), token: 'tok_test_123' }),
      })
    })

    await openSettings(page)
    await settingsSectionNav(page).getByRole('button', { name: 'Access' }).click()
    await expect(page.getByText('No API keys yet. Create one to allow MCP clients to connect.')).toBeVisible()

    await page.getByRole('button', { name: '+ Add Key' }).click()
    await expect(page.getByRole('heading', { name: 'Create API Key' })).toBeVisible()

    await page.locator('#key-name').fill('CI pipeline key')
    // Label for value 'developer' — see KEY_GROUP_OPTIONS in ApiKeySettings.vue.
    await selectListboxOption(page, page.locator('#key-group'), 'Developer — tasks:read, tasks:write, pipeline:control')
    await page.getByRole('button', { name: 'Create Key' }).click()

    await expect.poll(() => posted).toEqual({
      name: 'CI pipeline key',
      scopes: ['tasks:read', 'tasks:write', 'pipeline:control'],
    })

    await expect(page.getByRole('heading', { name: 'Your new API key' })).toBeVisible()

    const cliBlock = page.getByRole('region', { name: 'CLI command' })
    await expect(cliBlock).toBeVisible()
    await expect(cliBlock).toContainText('claude mcp add')
    await expect(cliBlock).toContainText('tok_test_123')
    await expect(page.locator('button[aria-label="Copy CLI command"]')).toBeVisible()

    await page.getByRole('button', { name: 'Done — I have saved the token' }).click()
    await expect(page.getByRole('heading', { name: 'Your new API key' })).toBeHidden()
  })

  test('Spawners section lists configured spawners', async ({ page }) => {
    await stubJson(page, '/api/settings/api-keys', [])

    await openSettings(page)
    await settingsSectionNav(page).getByRole('button', { name: 'Agents' }).click()

    await expect(page.getByRole('table').getByText('Claude Code')).toBeVisible()
    await expect(page.getByRole('button', { name: '+ New Spawner' })).toBeVisible()
  })

  test('Pipeline section reads maxParallelOrchestrators and stageTimeoutSeconds from config', async ({ page }) => {
    await stubJson(page, '/api/settings/api-keys', [])
    await stubJson(page, '/api/pipeline/config', pipelineConfigFixture())

    await openSettings(page)
    await settingsSectionNav(page).getByRole('button', { name: 'Agents' }).click()

    await expect(page.locator('#pc-parallel')).toHaveValue('4')
    await expect(page.locator('#pc-timeout')).toHaveValue('1800')
  })

  test('Palette and Mode cards apply immediately and survive a reload', async ({ page }) => {
    await stubJson(page, '/api/settings/api-keys', [])

    await openSettings(page)
    await page.getByTestId('settings-mode-dark').click()
    await page.getByTestId('settings-palette-forest').click()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'forest-dark')
    await expect(page.getByTestId('settings-palette-forest')).toHaveAttribute('aria-checked', 'true')

    await page.reload()
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'forest-dark')
  })

  test('the jump chips replace the sub-nav on a phone and scroll to the group', async ({ page }) => {
    await stubJson(page, '/api/settings/api-keys', [])
    await page.setViewportSize({ width: 390, height: 844 })

    await openSettings(page)
    await settingsSectionNav(page).getByRole('button', { name: 'Agents' }).click()
    const jump = page.getByRole('group', { name: 'Jump to group' })
    await expect(jump).toBeVisible()
    await jump.getByRole('button', { name: 'Pipeline defaults' }).click()
    await expect(jump.getByRole('button', { name: 'Pipeline defaults' })).toHaveAttribute('aria-pressed', 'true')
  })

  test('a grouped panel shows its title once', async ({ page }) => {
    await stubJson(page, '/api/settings/api-keys', [])

    await openSettings(page)
    await settingsSectionNav(page).getByRole('button', { name: 'Integrations' }).click()
    await expect(page.locator('#s-github')).toBeVisible()
    await expect(page.locator('#s-github').getByRole('heading', { name: 'GitHub', exact: true })).toHaveCount(1)
  })

  test('Updates offers the beta channel, saves it on the server, and labels a release candidate', async ({ page }) => {
    await stubJson(page, '/api/settings/api-keys', [])
    const rc = { version: '0.4.0-rc.1', prerelease: true, notes: '', url: 'https://example.invalid/r', publishedAt: '' }
    await stubJson(page, '/api/update', { current: '0.3.0', enabled: true, available: true, method: 'self', latest: rc })

    await openSettings(page)
    await expect(page.getByTestId('update-rc')).toHaveText('Release candidate')
    await expect(page.getByTestId('update-badge-rc')).toHaveText('Release candidate')
    const toggle = page.getByRole('switch', { name: 'Beta: release candidates' })
    await expect(toggle).toHaveAttribute('aria-checked', 'false')
    await toggle.click()
    await expect(toggle).toHaveAttribute('aria-checked', 'true')

    // The real settings API kept it: a reload reads it back.
    await page.reload()
    await page.getByTestId('footer-settings').click()
    await expect(page.getByRole('switch', { name: 'Beta: release candidates' })).toHaveAttribute('aria-checked', 'true')
    await page.getByRole('switch', { name: 'Beta: release candidates' }).click()
    await expect(page.getByRole('switch', { name: 'Beta: release candidates' })).toHaveAttribute('aria-checked', 'false')
  })
})
