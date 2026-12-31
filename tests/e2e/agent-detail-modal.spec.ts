import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { parkPointerOffNav, stubAuthDisabled, stubJson, stubStream } from './helpers'

function agentWithTools() {
  return {
    pid: 5151,
    sessionId: 'sess-xyz',
    provider: 'claude',
    projectName: 'agent-dashboard',
    projectPath: '/repo/agent-dashboard',
    cwd: '/repo/agent-dashboard',
    status: 'active',
    working: true,
    lastActivity: new Date().toISOString(),
    uptime: 300,
    liveInjectable: true,
    channelAvailable: true,
    tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
    costEstimate: 0,
    // The modal's Details panel renders eagerly (its tab is selected by default)
    // and formats these two figures; formatCost() calls .toFixed() unguarded, so
    // omitting them throws during render and the dialog never mounts.
    cacheCreationCostEstimate: 0,
    cacheReadCostEstimate: 0,
    healthScore: 80,
    lastTools: [{ name: 'Read', detail: 'src/main.ts' }],
    tasks: [],
    subagents: [],
  }
}

async function stubAgents(page: Page) {
  await stubJson(page, '/api/agents', [agentWithTools()])
  await stubStream(page)
}

test.describe('fleet session page', () => {
  test.beforeEach(async ({ page }) => {
    // The row this suite clicks lives on the fleet view, not the landing view.
    await page.addInitScript(() => {
      localStorage.setItem('agent-active-view', 'fleet')
    })
    await stubAuthDisabled(page)
    await stubAgents(page)
    // The conversation polls these on mount; stub them so it stays
    // quiet (no error toast, no 503 noise) and the run is deterministic.
    await stubJson(page, '/api/agents/sess-xyz/output', { messages: [] })
    await stubJson(page, '/api/agents/sess-xyz/replies', { replies: [] })
  })

  test('opens over the whole page from the row and closes with Escape, returning focus to the row', async ({ page }) => {
    await page.goto('/')
    await parkPointerOffNav(page)

    const row = page.getByTestId('fleet-row').filter({ hasText: 'Agent Dashboard' })
    await row.getByTestId('fleet-row-open').click()

    const panel = page.getByTestId('fleet-detail')
    await expect(panel).toBeVisible()
    // A page, not a modal: the other sessions stay one click away.
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(row).toBeHidden()
    await expect(page.getByTestId('fleet-switch').getByRole('button', { name: 'Agent Dashboard' })).toHaveAttribute('aria-current', 'true')
    await expect(panel.getByTestId('fleet-detail-title')).toContainText('Agent Dashboard')
    await expect(panel.getByTestId('fleet-detail-knowhow')).toContainText('No notes yet')
    await expect(panel.getByLabel('Chat transcript')).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(panel).toBeHidden()
    await expect(row.getByTestId('fleet-row-open')).toBeFocused()
  })

  test('closes via the back button', async ({ page }) => {
    await page.goto('/')
    await parkPointerOffNav(page)

    await page.getByTestId('fleet-row-open').first().click()
    const panel = page.getByTestId('fleet-detail')
    await expect(panel).toBeVisible()

    await panel.getByRole('button', { name: 'Back to all sessions' }).click()
    await expect(panel).toBeHidden()
  })

  test('Ask Kontor session attaches the agent and opens the dock', async ({ page }) => {
    await page.goto('/')
    await parkPointerOffNav(page)

    await page.getByTestId('fleet-row-open').first().click()
    await page.getByTestId('fleet-detail-ask').click()

    await expect(page.getByTestId('topbar-dock')).toHaveAttribute('aria-pressed', 'true')
  })

  test('Stop asks once, by keyboard, and the row leaves the list', async ({ page }) => {
    const sent: unknown[] = []
    await stubStream(page, () => sent.length ? [] : [agentWithTools()])
    await page.route('/api/agents/5151/stop', (route) => {
      sent.push(route.request().postDataJSON())
      return route.fulfill({ json: { ok: true } })
    })
    await page.goto('/')
    await parkPointerOffNav(page)
    await page.getByTestId('fleet-row-open').first().click()

    const stop = page.getByRole('button', { name: 'Stop Agent Dashboard' })
    await stop.focus()
    await page.keyboard.press('Enter')
    const dialog = page.getByRole('dialog', { name: 'Stop this session?' })
    await expect(dialog).toContainText('/repo/agent-dashboard')
    await expect(dialog.getByRole('button', { name: 'Keep running' })).toBeFocused()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    await expect(stop).toBeFocused()
    expect(sent).toEqual([])

    await page.keyboard.press('Enter')
    await dialog.getByRole('button', { name: 'Stop session' }).click()
    await expect(dialog).toBeHidden()
    expect(sent).toEqual([{ sessionId: 'sess-xyz' }])
    await expect(page.getByTestId('fleet-row')).toHaveCount(0, { timeout: 15_000 })
  })

  test('keeps the list position, the conversation in one scroller and the page inside a narrow window', async ({ page }) => {
    const agents = Array.from({ length: 40 }, (_, i) => ({ ...agentWithTools(), pid: 6000 + i, sessionId: `sess-${i}`, sessionTitle: `Session ${i}` }))
    await stubJson(page, '/api/agents', agents)
    // This machine's Claude login must not put a notice above the list.
    await stubJson(page, '/api/cloud-accounts', [])
    await stubJson(page, '/api/cloud-accounts/sessions', [])
    await stubStream(page, () => agents)
    await page.route(/\/api\/agents\/sess-\d+\/output/, route => route.fulfill({ json: { messages: Array.from({ length: 40 }, (_, i) => [
      { role: 'assistant', content: `Answer ${i}`, timestamp: new Date(2026, 0, 1, 10, i).toISOString() },
      { role: 'tool_call', content: 'Read', toolName: 'Read', detail: `/repo/agent-dashboard/${'long-folder-name/'.repeat(6)}${i}.ts`, timestamp: new Date(2026, 0, 1, 10, i, 5).toISOString() },
    ]).flat() } }))
    await page.route(/\/api\/agents\/sess-\d+\/replies/, route => route.fulfill({ json: { replies: [] } }))
    await page.goto('/')
    await parkPointerOffNav(page)

    const row = page.getByTestId('fleet-row-open').nth(30)
    await row.scrollIntoViewIfNeeded()
    // Off the centre, where focusing the row would put it anyway.
    await page.locator('#main-content').evaluate(el => el.scrollBy(0, -150))
    // Where the row is on screen: scrollTop also changes when the page above it grows.
    const top = async () => Math.round((await row.boundingBox())!.y)
    const before = await top()
    await row.click()

    const chat = page.getByLabel('Chat transcript')
    await expect(chat).toContainText('Answer 39')
    await expect.poll(() => chat.evaluate(el => el.scrollHeight - el.scrollTop - el.clientHeight)).toBeLessThan(2)
    expect(await page.locator('#main-content').evaluate(el => el.scrollHeight - el.clientHeight)).toBe(0)

    for (const width of [400, 700]) {
      await page.setViewportSize({ width, height: 760 })
      await page.getByTestId('chat-tools').last().locator('summary').first().click()
      const wide = await page.locator('#main-content, #main-content *').evaluateAll(els => els.filter(el => el.scrollWidth > el.clientWidth + 1 && ['auto', 'scroll'].includes(getComputedStyle(el).overflowX)).map(el => el.className))
      expect(wide).toEqual([])
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0)
      const info = page.getByTestId('fleet-detail-info')
      await expect(page.getByTestId('fleet-detail-facts')).toBeHidden()
      await info.click()
      await expect(page.getByTestId('fleet-detail-facts')).toBeVisible()
      await page.keyboard.press('Escape')
      await expect(page.getByTestId('fleet-detail-facts')).toBeHidden()
      await expect(info).toBeFocused()
    }

    await page.setViewportSize({ width: 1280, height: 720 })
    // Beside every control: the page still has the focus.
    await page.getByTestId('fleet-detail-title').click()
    await page.getByTestId('fleet-detail-facts').click()
    await page.keyboard.press('Escape')
    await expect(page.getByTestId('fleet-detail')).toBeHidden()
    await expect.poll(top).toBe(before)
  })

  // The triage band is off screen behind the open session, so its keys must not decide anything there.
  test('ends the conversation with the held permission and leaves the hidden band alone', async ({ page }) => {
    const waiting = { ...agentWithTools(), working: false, waitingFor: 'permission', pipelineTaskId: 't1', pendingPermissions: [{ id: 'p1', tool: 'Bash', pattern: 'go test ./...' }] }
    await stubJson(page, '/api/agents', [waiting])
    await stubStream(page, () => [waiting])
    const decided: string[] = []
    page.on('request', r => r.method() === 'POST' && r.url().includes('permission') && decided.push(r.url()))
    await page.goto('/')
    await parkPointerOffNav(page)
    await page.getByTestId('fleet-row-open').first().click()
    await expect(page.getByLabel('Chat transcript').getByTestId('agent-pending-permissions')).toContainText('Bash(go test ./...)')
    await expect(page.getByTestId('fleet-detail-allow')).toBeVisible()
    await page.keyboard.press('n')
    await page.keyboard.press('a')
    await page.waitForTimeout(300)
    expect(decided).toEqual([])
  })
})
