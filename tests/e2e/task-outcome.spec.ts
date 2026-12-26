import type { Page } from '@playwright/test'
import type { TaskChanges } from '../../src/features/pipeline/taskWork'
import type { PipelineTask } from '../../src/types'
import { expect, test } from '@playwright/test'
import { stubAgents, stubAuthDisabled, stubJson } from './helpers'

const TASK = {
  id: 't1',
  slug: 'export-csv',
  title: 'Export the table as CSV',
  description: 'desc',
  cwd: '/repo',
  worktreePath: '/worktrees/export-csv',
  sourceBranch: null,
  targetBranch: null,
  currentStage: 'done',
  latestStageRunStatus: 'done',
  parentTaskId: null,
  maxIterations: 20,
  tokenBudget: 0,
  costBudgetCents: 0,
  createdAt: '2026-12-26T09:00:00Z',
  updatedAt: '2026-12-26T10:00:00Z',
  metadata: {},
  silverBullet: false,
  planMode: false,
  priority: 'medium',
  userId: '',
} satisfies PipelineTask

const ON = { enabled: true, reason: '' }
const CHANGES: TaskChanges = {
  available: true,
  reason: '',
  branch: 'feat/export-csv',
  target: 'main',
  hasWorktree: true,
  branchIsKontors: true,
  base: 'aaaa',
  head: 'bbbb',
  revision: 'cccc',
  commits: [{ sha: 'bbbb', subject: 'feat: export the table as CSV' }],
  files: [{ path: 'src/export.ts', oldPath: null, status: 'modified', additions: 2, deletions: 1, binary: false }],
  truncated: false,
  dirty: ['notes.txt'],
  dirtyCount: 1,
  actions: { followUp: ON, merge: ON, pullRequest: ON, discard: ON },
  outcome: null,
}
const PATCH = `diff --git a/src/export.ts b/src/export.ts
--- a/src/export.ts
+++ b/src/export.ts
@@ -10,3 +10,4 @@ export function toCsv(rows: Row[]) {
   const head = Object.keys(rows[0])
-  return rows.map(r => head.map(h => r[h]).join(',')).join('\\n')
+  const quote = (v: unknown) => \`"\${String(v).replaceAll('"', '""')}"\`
+  return [head, ...rows.map(r => head.map(h => r[h]))].map(line => line.map(quote).join(',')).join('\\n')
 }
`

async function openTask(page: Page, paired = true, changes = CHANGES): Promise<void> {
  await stubAuthDisabled(page)
  await stubAgents(page)
  await stubJson(page, '/api/projects', [])
  await stubJson(page, '/api/pairing', { paired, nonce: 'n' })
  await stubJson(page, '/api/tasks', [TASK])
  await stubJson(page, '/api/tasks/t1', TASK)
  for (const list of ['stage-runs', 'permissions', 'permission-requests', 'feedback', 'checkpoints'])
    await stubJson(page, `/api/tasks/t1/${list}`, [])
  await stubJson(page, '/api/tasks/t1/changes', changes)
  await stubJson(page, '/api/tasks/t1/changes/file', { patch: PATCH, tooLarge: false })
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Primary' }).getByRole('button', { name: 'Pipeline' }).click()
  await page.getByRole('button', { name: `Open task ${TASK.title}` }).click()
}

test.describe('After a task\'s run', () => {
  test('reads the change, comments on two lines and sends them, all by keyboard', async ({ page }) => {
    await openTask(page)
    await page.route('/api/tasks/t1/follow-up', route => route.fulfill({ status: 202, json: {} }))

    await page.getByRole('tab', { name: 'Overview' }).focus()
    await page.keyboard.press('ArrowRight')
    await expect(page.getByRole('tab', { name: 'Changes' })).toHaveAttribute('aria-selected', 'true')
    const file = page.getByRole('button', { name: /src\/export\.ts/ })
    await file.focus()
    await page.keyboard.press('Enter')

    // One stop for the whole file, then the arrow keys.
    await expect(page.getByRole('button', { name: 'Comment on line 10', exact: true })).toBeVisible()
    await page.keyboard.press('Tab')
    await expect(page.getByRole('button', { name: 'Comment on line 10', exact: true })).toBeFocused()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await page.keyboard.type('Why was this wrong?')
    await page.keyboard.press('Tab')
    await page.keyboard.press('Enter')
    await expect(page.getByRole('button', { name: 'Comment on removed line 11', exact: true })).toBeFocused()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await page.keyboard.type('Name it escape')
    await page.keyboard.press('Tab')
    await page.keyboard.press('Enter')
    await expect(page.getByRole('tab', { name: 'Changes (2)' })).toBeVisible()

    await page.getByRole('button', { name: 'Request changes' }).focus()
    await page.keyboard.press('Enter')
    await expect(page.getByText('2 line comments will be sent')).toBeVisible()
    await page.getByLabel('What should the agent change?').fill('Also add a test')
    const request = page.waitForRequest('/api/tasks/t1/follow-up')
    await page.getByRole('button', { name: 'Send', exact: true }).click()
    expect((await request).postDataJSON()).toEqual({
      message: 'Also add a test',
      comments: [
        { path: 'src/export.ts', line: 11, side: 'old', quote: '  return rows.map(r => head.map(h => r[h]).join(\',\')).join(\'\\n\')', text: 'Why was this wrong?' },
        // eslint-disable-next-line no-template-curly-in-string
        { path: 'src/export.ts', line: 11, side: 'new', quote: '  const quote = (v: unknown) => `"${String(v).replaceAll(\'"\', \'""\')}"`', text: 'Name it escape' },
      ],
      includeChecks: false,
    })
    await expect(page.getByRole('tab', { name: 'Changes', exact: true })).toBeVisible()
    await expect(page.getByRole('tab', { name: 'Overview' })).toBeFocused()
  })

  test('keeps a comment that is still being typed through a reload, and sends it', async ({ page }) => {
    await openTask(page)
    await page.route('/api/tasks/t1/follow-up', route => route.fulfill({ status: 202, json: {} }))
    await page.getByRole('tab', { name: 'Changes' }).click()
    await page.getByRole('button', { name: /src\/export\.ts/ }).click()
    await page.getByRole('button', { name: 'Comment on line 11', exact: true }).click()
    await page.keyboard.type('Name it escape')
    await page.reload()

    await page.getByRole('button', { name: `Open task ${TASK.title}` }).click()
    await page.getByRole('tab', { name: 'Changes (1)' }).click()
    await expect(page.getByRole('textbox', { name: 'Comment on line 11', exact: true })).toHaveValue('Name it escape')
    await page.getByRole('button', { name: 'Request changes' }).click()
    await expect(page.getByText('1 line comment will be sent')).toBeVisible()
    const request = page.waitForRequest('/api/tasks/t1/follow-up')
    await page.getByRole('button', { name: 'Send', exact: true }).click()
    expect((await request).postDataJSON().comments).toMatchObject([{ line: 11, side: 'new', text: 'Name it escape' }])
  })

  test('discards on the second click, after the panel said what goes', async ({ page }) => {
    await openTask(page)
    const discards: unknown[] = []
    await page.route('/api/tasks/t1/discard', (route) => {
      discards.push(route.request().postDataJSON())
      return route.fulfill({ json: { kept: [] } })
    })
    await page.getByRole('button', { name: 'Discard…' }).click()
    const panel = page.getByTestId('discard-panel')
    await expect(panel).toContainText('notes.txt')
    await expect(panel.getByRole('button', { name: 'Keep it' })).toBeFocused()
    expect(discards).toEqual([])
    await panel.getByRole('button', { name: 'Discard this work' }).click()
    await expect(panel).toBeHidden()
    expect(discards).toEqual([{ expectedHead: 'bbbb', expectedRevision: 'cccc' }])
  })

  test('keeps every line of the bar within reach on a phone', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 667 })
    const reason = 'The worktree has 1 uncommitted file. Commit or remove it first.'
    await openTask(page, true, { ...CHANGES, actions: { ...CHANGES.actions, merge: { enabled: false, reason }, pullRequest: { enabled: false, reason } } })
    await expect(page.getByTestId('action-reason')).toBeInViewport({ ratio: 1 })
    await page.getByRole('button', { name: 'Request changes' }).click()
    await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeInViewport({ ratio: 1 })
  })

  test('tells an unpaired browser how to pair and still takes a change request', async ({ page }) => {
    await openTask(page, false)
    const bar = page.getByTestId('task-outcome-bar')
    await expect(bar.getByTestId('pairing-hint')).toBeVisible()
    await expect(bar.getByRole('button', { name: /Merge|Discard|pull request/ })).toHaveCount(0)
    await expect(bar.getByRole('button', { name: 'Request changes' })).toBeEnabled()
  })
})
