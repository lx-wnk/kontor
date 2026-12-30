import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import TaskOverviewTab from '@/features/pipeline/components/task/TaskOverviewTab.vue'
import { TaskConceptKey, TaskDetailsKey, TaskRefKey } from '@/features/pipeline/composables/taskModalContext'

vi.mock('@/components/AgentChatStream.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/features/pipeline/components/RefineStatusPanel.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/features/pipeline/components/StageOutputView.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/components/ui/AppChip.vue', () => ({ default: { template: '<span><slot /></span>' } }))

function makeTask(overrides: Record<string, unknown> = {}) {
  return {
    id: 'task-1',
    slug: 'my-task',
    title: 'Test Task',
    description: null,
    cwd: '/home/user',
    worktreePath: null,
    sourceBranch: null,
    targetBranch: null,
    currentStage: 'ready',
    currentIteration: 0,
    maxIterations: 10,
    tokenBudget: null,
    costBudgetCents: null,
    createdAt: new Date().toISOString(),
    updatedAt: new Date().toISOString(),
    metadata: null,
    silverBullet: false,
    priority: 'medium',
    userId: null,
    projectId: null,
    spawnerId: null,
    parentTaskId: null,
    activeSessionId: null,
    activePid: null,
    latestStageRunStatus: null,
    blockedByPendingPermissions: false,
    refineStatus: null,
    refineError: null,
    isBlocked: false,
    ...overrides,
  }
}

function makeDetails() {
  return {
    stageRuns: ref([]),
    pendingRequests: ref([]),
    latestStageRun: ref(null),
    latestRunError: ref(null),
    latestRunAgentMessage: ref(null),
    sessionAgentText: ref(null),
    sessionAgentTextLoading: ref(false),
    pipelineAgent: ref(null),
    totalTokensUsed: ref(0),
    totalCostCents: ref(0),
    permissions: ref([]),
    pendingByStageRun: ref([]),
    isActing: ref(false),
    actionError: ref(''),
    actionSuccess: ref(''),
    handleAction: vi.fn(),
    isFailedRun: ref(false),
  }
}

function mountTab(taskOverrides: Record<string, unknown> = {}, concept: { spec?: string, plan?: string } = {}, stageRuns: unknown[] = []) {
  const task = ref(makeTask(taskOverrides))
  const details = { ...makeDetails(), stageRuns: ref(stageRuns) }
  return mount(TaskOverviewTab, {
    global: {
      provide: {
        [TaskRefKey as symbol]: task,
        [TaskDetailsKey as symbol]: details,
        [TaskConceptKey as symbol]: { spec: ref(concept.spec ?? null), plan: ref(concept.plan ?? null), lastReply: ref(''), phases: ref([]) },
      },
    },
  })
}

describe('taskOverviewTab — pull request notice', () => {
  it('says why the pull request was not created', () => {
    const notice = mountTab({ currentStage: 'done', prError: 'gh: not logged in' }).find('[data-testid="task-pr-error"]')
    expect(notice.text()).toContain('gh: not logged in')
  })

  it('stays away without an error', () => {
    expect(mountTab({ currentStage: 'done' }).find('[data-testid="task-pr-error"]').exists()).toBe(false)
  })
})

describe('taskOverviewTab — project check', () => {
  const run = (iteration: number, checkResult: unknown, stage = 'implementation') => ({ id: `${stage}-${iteration}`, stage, iteration, status: 'done', checkResult })
  const passed = { status: 'passed', command: 'make test', startedAt: '2026-12-30T10:00:00Z', endedAt: '2026-12-30T10:00:01Z' }

  it('shows the check of the newest implementation only', () => {
    const check = (runs: unknown[]) => mountTab({ currentStage: 'done' }, {}, runs).find('[data-testid="project-check"]')
    expect(check([run(0, passed), run(0, null, 'self_review')]).text()).toContain('make test')
    expect(check([run(0, passed), run(1, null)]).exists()).toBe(false)
  })

  it('shows the picture of the newest implementation only', () => {
    const picture = (runs: unknown[]) => mountTab({ currentStage: 'done' }, {}, runs).find('[data-testid="try-out"] img')
    const tried = { ...run(0, null), tryResult: passed }
    expect(picture([tried, run(0, null, 'self_review')]).exists()).toBe(true)
    expect(picture([tried, run(1, null)]).exists()).toBe(false)
  })
})

describe('taskOverviewTab — concept', () => {
  const viewer = (w: ReturnType<typeof mountTab>) => w.find('[data-testid="concept-viewer"]')

  it('shows nothing without a spec or plan', () => {
    expect(viewer(mountTab({ currentStage: 'backlog' })).exists()).toBe(false)
  })

  it('is open while the spec waits for approval, and closed after that', () => {
    const concept = { spec: 'The spec', plan: 'The plan' }
    expect(viewer(mountTab({ currentStage: 'backlog' }, concept)).text()).toMatch(/The spec[\s\S]*The plan/)
    expect(viewer(mountTab({ currentStage: 'implementation' }, concept)).text()).toBe('Spec and plan')
  })
})
