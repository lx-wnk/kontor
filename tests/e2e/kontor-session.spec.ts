import { expect, test } from '@playwright/test'
import { stubAuthDisabled, stubJson, stubStream } from './helpers'

const PID = 4242

test('Mission input starts a Kontor session instead of creating a task', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('agent-active-view', 'page:zentrale'))
  await stubAuthDisabled(page)
  await stubJson(page, '/api/agents', [])
  await stubStream(page)
  await stubJson(page, '/api/tasks', [])
  await stubJson(page, '/api/config', { mcpServerName: 'agent-dashboard', mcpEndpoint: '/api/mcp' })
  await stubJson(page, '/api/spawners', [])
  await stubJson(page, '/api/github/summary', { error: 'github is not configured' }, 503)

  let running = false
  const prompts: unknown[] = []
  await page.route(/\/api\/kontor-session$/, async (route) => {
    if (route.request().method() === 'POST') {
      prompts.push(route.request().postDataJSON())
      running = true
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ pid: running ? PID : null }) })
  })

  const taskPosts: string[] = []
  page.on('request', (req) => {
    if (req.method() === 'POST' && new URL(req.url()).pathname === '/api/tasks')
      taskPosts.push(req.url())
  })

  await page.goto('/')
  // Wait for the collapsed tile — the Kontor widget is behind an async chunk,
  // and pressing '/' before it mounts its own key listener is a race.
  await expect(page.getByTestId('kontor-collapsed')).toBeVisible()
  await page.locator('body').press('/')
  await expect(page.getByTestId('kontor-expanded')).toBeVisible()
  await expect(page.getByTestId('kontor-state')).toHaveText('No session')

  const input = page.getByTestId('kontor-input')
  await input.fill('Plan phase 4 of the dashboard')
  await expect(page.getByTestId('kontor-reading-label')).toHaveText('START KONTOR')
  await input.press('Enter')

  await expect(page.getByTestId('kontor-state')).toHaveText('Running')
  await expect(input).toHaveValue('')
  expect(prompts).toEqual([{ prompt: 'Plan phase 4 of the dashboard' }])
  expect(taskPosts).toEqual([])
})

// The dock sends the page it is looking at with every message the user writes.
const onZentrale = (text: string) => `Context:\n- page: Zentrale\n\n${text}`

async function stubKontorShell(page: import('@playwright/test').Page, prompts: unknown[], messages: unknown[]) {
  await stubAuthDisabled(page)
  await stubJson(page, '/api/agents', [])
  await stubStream(page)
  await stubJson(page, '/api/tasks', [])
  await stubJson(page, '/api/spawners', [])
  await stubJson(page, '/api/github/summary', { error: 'github is not configured' }, 503)
  let running = false
  await page.route(/\/api\/kontor-session$/, async (route) => {
    if (route.request().method() === 'POST') {
      prompts.push(route.request().postDataJSON())
      running = true
    }
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ pid: running ? PID : null }) })
  })
  await page.route(new RegExp(`/api/agents/${PID}/message$`), async (route) => {
    messages.push(route.request().postDataJSON())
    await route.fulfill({ status: 200, contentType: 'application/json', body: '{}' })
  })
}

test.describe('Kontor session dock', () => {
  test('the topbar opens the dock; Enter starts the session with the typed text, Esc closes it', async ({ page }) => {
    const prompts: unknown[] = []
    const messages: unknown[] = []
    await stubKontorShell(page, prompts, messages)
    await page.goto('/')
    await page.getByTestId('topbar-dock').click()
    const input = page.getByTestId('kontor-dock-input')
    await expect(input).toBeFocused()
    await expect(page.getByTestId('kontor-dock-page')).toHaveText('Zentrale')

    await input.fill('What needs me?')
    await input.press('Shift+Enter')
    expect(prompts).toEqual([])
    await input.fill('What needs me?')
    await input.press('Enter')
    await expect.poll(() => prompts).toEqual([{ prompt: onZentrale('What needs me?') }])
    await expect(input).toHaveValue('')

    await input.fill('And the pipeline?')
    await input.press('Enter')
    await expect.poll(() => messages).toEqual([{ message: onZentrale('And the pipeline?') }])

    await input.fill('Half a thought')
    await input.press('Escape')
    await expect(page.getByTestId('kontor-dock')).toHaveCount(0)
    await expect(page.getByTestId('topbar-dock')).toBeFocused()
    await page.getByTestId('topbar-dock').click()
    await expect(page.getByTestId('kontor-dock-input')).toHaveValue('Half a thought')
    expect(messages).toHaveLength(1)
  })

  test('the Zentrale composer hands its text to the dock, which sends it once', async ({ page }) => {
    const prompts: unknown[] = []
    await stubKontorShell(page, prompts, [])
    await page.goto('/')
    const composer = page.getByTestId('zentrale-composer-input')
    await composer.fill('Summarise today')
    await composer.press('Enter')
    await expect(page.getByTestId('kontor-dock')).toBeVisible()
    await expect.poll(() => prompts).toEqual([{ prompt: onZentrale('Summarise today') }])
    await page.waitForTimeout(300)
    expect(prompts).toHaveLength(1)
  })

  test('what was sent shows at once; the dock pops out into a window, comes back and can be made wider', async ({ page }) => {
    await stubKontorShell(page, [], [])
    await page.goto('/')
    await page.getByTestId('topbar-dock').click()
    const input = page.getByTestId('kontor-dock-input')
    await input.fill('What needs me?')
    await input.press('Enter')
    await expect(page.getByTestId('kontor-dock')).toContainText('What needs me?')
    await expect(page.getByTestId('chat-progress')).toBeVisible()

    await input.fill('Half a thought')
    const narrow = (await page.getByTestId('kontor-dock').boundingBox())!.width
    await page.getByTestId('kontor-dock-popout').click()
    const dialog = page.getByRole('dialog')
    await expect(dialog.getByTestId('kontor-dock-input')).toBeFocused()
    await expect(dialog.getByTestId('kontor-dock-input')).toHaveValue('Half a thought')
    expect((await page.getByTestId('kontor-dock').boundingBox())!.width).toBeGreaterThan(narrow * 1.5)
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await expect(input).toBeFocused()

    const handle = page.getByTestId('kontor-dock-resize')
    const box = (await handle.boundingBox())!
    await page.mouse.move(box.x + 4, box.y + 200)
    await page.mouse.down()
    await page.mouse.move(box.x - 116, box.y + 200)
    await page.mouse.up()
    const width = async () => (await page.getByTestId('shell-dock').boundingBox())!.width
    expect(await width()).toBeGreaterThan(500)
    const dragged = await width()
    await page.reload()
    await page.getByTestId('topbar-dock').click()
    await expect(page.getByTestId('shell-dock')).toBeVisible()
    await expect.poll(width).toBe(dragged)
  })

  test('the palette opens the dock', async ({ page }) => {
    await stubKontorShell(page, [], [])
    await page.goto('/')
    await expect(page.getByTestId('zentrale-view')).toBeVisible()
    await page.keyboard.press('ControlOrMeta+k')
    await page.getByRole('combobox').fill('kontor session')
    await page.keyboard.press('Enter')
    await expect(page.getByTestId('kontor-dock')).toBeVisible()
  })
})
