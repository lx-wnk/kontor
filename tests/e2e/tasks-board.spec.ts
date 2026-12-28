import type { PipelineTask } from '../../src/types'
import { expect, test } from '@playwright/test'
import { stubAuthDisabled, stubJson, stubStream } from './helpers'

const TASK: PipelineTask = {
  id: 't1',
  slug: 'my-task',
  title: 'My Task',
  description: 'desc',
  cwd: '/tmp',
  worktreePath: '',
  sourceBranch: 'main',
  targetBranch: 'main',
  currentStage: 'implementation',
  parentTaskId: null,
  maxIterations: 3,
  tokenBudget: 0,
  costBudgetCents: 0,
  createdAt: new Date().toISOString(),
  updatedAt: new Date().toISOString(),
  metadata: {},
  silverBullet: false,
  planMode: false,
  priority: 'medium',
  userId: '',
  rank: 0,
  needsUser: false,
}

async function stubPipelineBoard(page: import('@playwright/test').Page, task: PipelineTask = TASK) {
  await stubAuthDisabled(page)

  await stubJson(page, '/api/agents', [])
  await stubStream(page)
  await stubJson(page, '/api/projects', [])

  await stubJson(page, '/api/tasks', [task])
  // A link may ask for its task before the list is there.
  await stubJson(page, '/api/tasks/t1', task)

  // The task-detail composables (useTaskDetails, useCheckpoints) fire eagerly
  // once the modal opens — stub each so no request is left pending.
  await stubJson(page, '/api/tasks/t1/stage-runs', [])
  await stubJson(page, '/api/tasks/t1/permissions', [])
  await stubJson(page, '/api/tasks/t1/permission-requests', [])
  await stubJson(page, '/api/tasks/t1/feedback', [])
  await stubJson(page, '/api/tasks/t1/checkpoints', [])
}

async function openPipeline(page: import('@playwright/test').Page) {
  await page.goto('/')
  await page
    .getByRole('navigation', { name: 'Primary' })
    .getByRole('button', { name: 'Pipeline' })
    .click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Pipeline')
}

test.describe('Pipeline board', () => {
  test('shows the Implementation stage on a task card', async ({ page }) => {
    await stubPipelineBoard(page)
    await openPipeline(page)

    await expect(page.getByText('Implementation', { exact: true }).first()).toBeVisible()
    await expect(page.getByRole('button', { name: 'Open task My Task' })).toBeVisible()
  })

  test('shows the five columns with the task under In progress', async ({ page }) => {
    await stubPipelineBoard(page)
    await openPipeline(page)

    const board = page.getByTestId('pipeline-board')
    for (const label of ['Backlog', 'Ready', 'Plan review', 'In progress', 'Done'])
      await expect(board.getByRole('region', { name: label })).toBeVisible()
    await expect(board.getByTestId('board-col-in_progress').getByRole('button', { name: 'Open task My Task' })).toBeVisible()
    await expect(board.getByTestId('board-col-ready').getByRole('button', { name: 'Open task My Task' })).toHaveCount(0)
  })

  test('opens the task modal, switches tabs, and closes it', async ({ page }) => {
    await stubPipelineBoard(page)
    await openPipeline(page)

    await page.getByRole('button', { name: 'Open task My Task' }).click()

    const dialog = page.getByRole('dialog')
    await expect(dialog).toBeVisible()
    await expect(page.getByRole('heading', { name: 'My Task' })).toBeVisible()

    const tablist = page.getByRole('tablist', { name: 'Task details' })
    const overviewTab = tablist.getByRole('tab', { name: 'Overview' })
    await expect(overviewTab).toHaveAttribute('aria-selected', 'true')

    const activityTab = tablist.getByRole('tab', { name: 'Activity' })
    await activityTab.click()
    await expect(activityTab).toHaveAttribute('aria-selected', 'true')
    await expect(page.getByText('No stage runs yet.')).toBeVisible()

    await dialog.getByRole('button', { name: 'Close' }).click()
    await expect(dialog).not.toBeVisible()
  })

  test('a notification link opens the task, and only once', async ({ page }) => {
    await stubPipelineBoard(page)
    await page.goto('/?open=failed%3At1')

    await expect(page.getByRole('dialog').getByRole('heading', { name: 'My Task' })).toBeVisible()
    await expect(page).toHaveURL(url => url.search === '')
  })

  test('a notification about a refinement opens its chat, not the task', async ({ page }) => {
    await stubPipelineBoard(page, { ...TASK, currentStage: 'backlog', latestStageRunStatus: 'awaiting_user', refineStatus: 'draft_ready', needsUser: true })
    await stubJson(page, '/api/refine/t1/turns', [{ id: 'a', role: 'assistant', content: 'Shall I go ahead?', phase: null }])
    await stubJson(page, '/api/refine/t1/status', { status: 'draft_ready' })
    await page.goto('/?open=task%3At1')

    await expect(page.getByRole('dialog').getByText('Shall I go ahead?')).toBeVisible()
    await expect(page.getByRole('tablist', { name: 'Task details' })).toHaveCount(0)
  })
})
