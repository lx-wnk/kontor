import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { parkPointerOffNav, stubAuthDisabled, stubEmptyStream, stubJson } from './helpers'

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
  await stubEmptyStream(page, '/api/agents/stream')
}

test.describe('fleet detail panel', () => {
  test.beforeEach(async ({ page }) => {
    // The row this suite clicks lives on the fleet view, not the landing view.
    await page.addInitScript(() => {
      localStorage.setItem('agent-active-view', 'fleet')
    })
    await stubAuthDisabled(page)
    await stubAgents(page)
    // The panel's chat stream polls these on mount; stub them so it stays
    // quiet (no error toast, no 503 noise) and the run is deterministic.
    await stubJson(page, '/api/agents/sess-xyz/output', { messages: [] })
    await stubJson(page, '/api/agents/sess-xyz/replies', { replies: [] })
  })

  test('opens beside the list from the row and closes with Escape, returning focus to the row', async ({ page }) => {
    await page.goto('/')
    await parkPointerOffNav(page)

    const row = page.getByTestId('fleet-row').filter({ hasText: 'Agent Dashboard' })
    await row.getByTestId('fleet-row-open').click()

    const panel = page.getByTestId('fleet-detail')
    await expect(panel).toBeVisible()
    // A panel in the pane, not a modal: the list stays reachable.
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await expect(row).toBeVisible()
    await expect(panel.getByTestId('fleet-detail-title')).toContainText('Agent Dashboard')
    await expect(panel.getByTestId('fleet-detail-knowhow')).toContainText('No notes yet')
    await expect(panel.getByLabel('Chat transcript')).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(panel).toBeHidden()
    await expect(row.getByTestId('fleet-row-open')).toBeFocused()
  })

  test('closes via the close button', async ({ page }) => {
    await page.goto('/')
    await parkPointerOffNav(page)

    await page.getByTestId('fleet-row-open').first().click()
    const panel = page.getByTestId('fleet-detail')
    await expect(panel).toBeVisible()

    await panel.getByRole('button', { name: 'Close details' }).click()
    await expect(panel).toBeHidden()
  })

  test('Ask Kontor session attaches the agent and opens the dock', async ({ page }) => {
    await page.goto('/')
    await parkPointerOffNav(page)

    await page.getByTestId('fleet-row-open').first().click()
    await page.getByTestId('fleet-detail-ask').click()

    await expect(page.getByTestId('topbar-dock')).toHaveAttribute('aria-pressed', 'true')
  })
})
