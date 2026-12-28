import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { stubAgents, stubAuthDisabled } from './helpers'

const NOTES = '**Before you update:** read this.\n\n### Added\n\n- **Search in conversations.** Finds what you said.\n- Cmd+, opens the settings\n\n## Install\n\ncurl it'
// Real notes run to 30 KB: they must not push the rest of the dialog out of sight.
const FILLER = Array.from({ length: 200 }, (_, i) => `Paragraph ${i}`).join('\n\n')
const latest = { version: '0.4.0-rc.11', prerelease: true, notes: NOTES.replace('## Install', `${FILLER}\n\n## Install`), url: 'https://example.invalid/r', publishedAt: '' }
const idle = { current: '0.4.0-rc.10', enabled: true, available: true, skipped: false, method: 'self', latest }

/** Stubs /api/update with a status the test moves on; `null` is a server that is gone. */
async function stubUpdate(page: Page) {
  const server: { status: object | null, posts: string[] } = { status: idle, posts: [] }
  await page.route(/\/api\/update(\/\w+)?$/, async (route) => {
    if (route.request().method() === 'POST') {
      server.posts.push(new URL(route.request().url()).pathname)
      return route.fulfill({ status: 202, json: { status: 'started' } })
    }
    return server.status ? route.fulfill({ json: server.status }) : route.abort('connectionrefused')
  })
  return server
}

const running = (state: string, done = 42e6) => ({ ...idle, progress: { state, version: latest.version, done, total: 42e6 } })

test.describe('update dialog', () => {
  test.beforeEach(async ({ page }) => {
    await stubAuthDisabled(page)
    await stubAgents(page, [{ sessionId: 'a', pid: 1, projectName: 'shop', cwd: '/shop', status: 'active', working: true, lastActivity: new Date().toISOString() }])
  })

  test('updates from the badge: notes, progress, cancel until installing, restart, confirmation', async ({ page }) => {
    const server = await stubUpdate(page)
    await page.goto('/')
    await page.getByTestId('update-badge').click()
    const dialog = page.getByRole('dialog', { name: 'Kontor 0.4.0-rc.11' })
    await expect(dialog).toContainText('You are running 0.4.0-rc.10')
    await expect(dialog.getByRole('heading', { name: 'What is new' })).toBeVisible()
    await expect(dialog.getByRole('listitem')).toHaveCount(2)
    await expect(dialog).not.toContainText('curl it')

    await expect(dialog.getByText('1 agent is working and keeps running during the restart.')).toBeInViewport()

    server.status = running('downloading', 25e6)
    await dialog.getByRole('button', { name: 'Update and restart' }).click()
    await expect(dialog.getByTestId('update-step')).toHaveText('Downloading, 25 of 42 MB')
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeEnabled()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeVisible()

    server.status = running('installing')
    await expect(dialog.getByTestId('update-step')).toHaveText('Installing')
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeDisabled()
    expect(server.posts).toEqual(['/api/update/apply'])

    server.status = null
    await expect(page.getByText('Server is restarting…')).toBeVisible()
    server.status = { ...idle, current: latest.version, available: false }
    await expect(page.getByText('Kontor was updated to 0.4.0-rc.11.')).toBeVisible({ timeout: 15_000 })
    await expect(page.getByTestId('update-badge')).toHaveCount(0)
  })
})
