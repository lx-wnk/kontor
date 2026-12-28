import type { TaskAutonomy } from '@/types'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import TaskDetailsTab from '@/features/pipeline/components/task/TaskDetailsTab.vue'
import { TaskDetailsKey, TaskRefKey } from '@/features/pipeline/composables/taskModalContext'

vi.mock('@/composables/useProjects', () => ({
  useProjects: () => ({ projects: ref([]) }),
}))

vi.mock('@/composables/useSpawners', () => ({
  useSpawners: () => ({ spawners: ref([]) }),
}))

vi.mock('@/features/pipeline/composables/useTasks', () => ({
  refreshTask: vi.fn().mockResolvedValue(undefined),
  fetchStageRuns: vi.fn().mockResolvedValue([]),
  fetchTaskPermissions: vi.fn().mockResolvedValue([]),
  fetchPendingPermissionRequests: vi.fn().mockResolvedValue([]),
  fetchTaskFeedback: vi.fn().mockResolvedValue([]),
  fetchDependencies: vi.fn().mockResolvedValue([]),
  fetchDependents: vi.fn().mockResolvedValue([]),
  fetchStageRunAgentOutput: vi.fn().mockResolvedValue(''),
}))

vi.mock('@/components/GitStatusPanel.vue', () => ({ default: { template: '<div data-testid="git-status" />' } }))
vi.mock('@/components/WorktreeCommandRunner.vue', () => ({ default: { template: '<div data-testid="command-runner" />' } }))
vi.mock('@/components/WorktreePanel.vue', () => ({ default: { template: '<div />' } }))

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

function mountTab(taskOverrides: Record<string, unknown> = {}, detailOverrides: Record<string, unknown> = {}) {
  const task = ref(makeTask(taskOverrides))
  const details = { ...makeDetails(), ...detailOverrides }
  return mount(TaskDetailsTab, {
    global: {
      provide: {
        [TaskRefKey as symbol]: task,
        [TaskDetailsKey as symbol]: details,
      },
    },
  })
}

describe('taskDetailsTab — cost', () => {
  it('shows the budgets only when set', () => {
    expect(mountTab({ costBudgetCents: 1250, tokenBudget: 2000 }).text()).toMatch(/Token Budget\s*2[.,]?000\s*Cost Budget\s*\$12\.50/)
    expect(mountTab({ costBudgetCents: 0 }).text()).not.toContain('Budget')
    expect(mountTab().text()).not.toContain('Budget')
  })

  it('says when a part of the cost is unknown', () => {
    const text = (cents: number) => mountTab({}, { totalTokensUsed: ref(10), totalCostCents: ref(cents), totalCostUnknown: ref(true) }).text()
    expect(text(0)).toMatch(/Cost\s*\?/)
    expect(text(150)).toContain('≥ $1.50')
  })
})

describe('taskDetailsTab — git', () => {
  const has = (w: ReturnType<typeof mountTab>, id: string) => w.find(`[data-testid="${id}"]`).exists()

  it('shows status and commands only for a worktree, once its section is opened', async () => {
    const w = mountTab({ worktreePath: '/wt/my-task', sourceBranch: 'feat/x' })
    expect(has(w, 'git-status')).toBe(false)
    const section = w.findAll('details').find(s => s.text().startsWith('Git status'))!
    ;(section.element as HTMLDetailsElement).open = true
    await section.trigger('toggle')
    expect([has(w, 'git-status'), has(w, 'command-runner'), has(w, 'task-branch')]).toEqual([true, true, false])
  })

  it('names the branch instead when there is no worktree', () => {
    const w = mountTab({ sourceBranch: 'feat/x' })
    expect([has(w, 'git-status'), has(w, 'command-runner')]).toEqual([false, false])
    expect(w.get('[data-testid="task-branch"]').text()).toContain('feat/x')
  })
})

describe('taskDetailsTab — autonomy selector', () => {
  // AppSelect is a custom listbox (button trigger + teleported panel), not a
  // native <select> — the selected value is asserted via the trigger's
  // rendered label instead of select.value (see DashboardToolbar.test.ts).
  // The server treats spec_gated and full alike, and a row without a value as manual.
  it.each([
    ['manual', 'Manual'],
    ['spec_gated', 'Automatic'],
    ['full', 'Automatic'],
    ['', 'Manual'],
  ])('shows the stored value %j as what it does', (autonomy, label) => {
    const wrapper = mountTab({ autonomy: autonomy as TaskAutonomy })
    expect(wrapper.get('[data-testid="task-autonomy-select"]').text()).toContain(label)
  })
})
