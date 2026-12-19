import type { PipelineStage, PipelineTask } from '@/types'
import { shallowMount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import PipelineBoard from '@/features/pipeline/components/PipelineBoard.vue'
import SortableTaskList from '@/features/pipeline/components/SortableTaskList.vue'

// Mutable state shared between vi.mock factory and test bodies.
// The factory's useTasks() function closes over this variable and reads
// its current value each time it is called (at component mount time),
// so setting it before shallowMount works correctly.
let mockStageMap: Partial<Record<PipelineStage, PipelineTask[]>> = {}

vi.mock('@/features/pipeline/composables/useTasks', () => ({
  useTasks: () => ({
    tasks: { value: [] as PipelineTask[] },
    pipelineTasks: { value: [] as PipelineTask[] },
    tasksByStageMap: {
      // Plain object — not reactive. Tests rely on initial render only.
      get value() { return mockStageMap },
    },
    isLoading: ref(false),
    error: ref(null),
    selectTask: vi.fn(),
    startStream: vi.fn(),
  }),
  reorderTask: vi.fn(),
  byActivityDesc: (a: PipelineTask, b: PipelineTask) =>
    new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
  byRank: (a: PipelineTask, b: PipelineTask) =>
    (a.rank ?? new Date(a.createdAt).getTime() * 1000) - (b.rank ?? new Date(b.createdAt).getTime() * 1000),
}))

vi.mock('@/composables/useProjects', () => ({
  useProjects: () => ({ projects: ref([]) }),
}))

// Prevent SortableTaskList (shallow stub) from calling real useSortable
vi.mock('@vueuse/integrations/useSortable', () => ({
  useSortable: vi.fn(),
}))

beforeEach(() => {
  mockStageMap = {}
})

function makeTask(id: string, overrides: Partial<PipelineTask> = {}): PipelineTask {
  return {
    id,
    slug: `slug-${id}`,
    title: `Task ${id}`,
    description: null,
    cwd: '/repo',
    worktreePath: null,
    sourceBranch: null,
    targetBranch: null,
    currentStage: 'ready',
    parentTaskId: null,
    maxIterations: 10,
    tokenBudget: null,
    costBudgetCents: null,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    metadata: null,
    silverBullet: false,
    planMode: false,
    priority: 'medium',
    userId: null,
    rank: null,
    needsUser: false,
    ...overrides,
  }
}

// Column order (R13): 0 backlog, 1 ready, 2 plan_review, 3 in_progress, 4 done
describe('pipelineBoard — columns', () => {
  it('renders the five columns', () => {
    const wrapper = shallowMount(PipelineBoard)
    expect(wrapper.findAll('[data-testid^="board-col-"]').map(c => c.attributes('data-testid')))
      .toEqual(['board-col-backlog', 'board-col-ready', 'board-col-plan_review', 'board-col-in_progress', 'board-col-done'])
    wrapper.unmount()
  })

  it('groups implementation, self-review and finalization under In progress', () => {
    mockStageMap = {
      implementation: [makeTask('a', { currentStage: 'implementation' })],
      self_review: [makeTask('b', { currentStage: 'self_review' })],
      finalization: [makeTask('c', { currentStage: 'finalization' })],
    }
    const wrapper = shallowMount(PipelineBoard)
    const tasks = wrapper.findAllComponents(SortableTaskList)[3].props('tasks') as PipelineTask[]
    expect(tasks.map(t => t.id).sort()).toEqual(['a', 'b', 'c'])
    wrapper.unmount()
  })

  it('puts on_hold tasks under In progress', () => {
    mockStageMap = { on_hold: [makeTask('h', { currentStage: 'on_hold', needsUser: true })] }
    const wrapper = shallowMount(PipelineBoard)
    const tasks = wrapper.findAllComponents(SortableTaskList)[3].props('tasks') as PipelineTask[]
    expect(tasks.map(t => t.id)).toEqual(['h'])
    wrapper.unmount()
  })

  it('puts cancelled tasks in Done', () => {
    mockStageMap = {
      done: [makeTask('d', { currentStage: 'done' })],
      cancelled: [makeTask('x', { currentStage: 'cancelled' })],
    }
    const wrapper = shallowMount(PipelineBoard)
    const tasks = wrapper.findAllComponents(SortableTaskList)[4].props('tasks') as PipelineTask[]
    expect(tasks.map(t => t.id).sort()).toEqual(['d', 'x'])
    wrapper.unmount()
  })

  it('keeps a task that needs the user in its own stage column', () => {
    mockStageMap = { ready: [makeTask('n', { currentStage: 'ready', needsUser: true })] }
    const wrapper = shallowMount(PipelineBoard)
    const tasks = wrapper.findAllComponents(SortableTaskList)[1].props('tasks') as PipelineTask[]
    expect(tasks.map(t => t.id)).toEqual(['n'])
    wrapper.unmount()
  })

  it('paints the gold count only on Plan review when plans wait', () => {
    mockStageMap = {
      plan_review: [makeTask('p', { currentStage: 'plan_review' })],
      ready: [makeTask('r', { currentStage: 'ready', needsUser: true })],
    }
    const wrapper = shallowMount(PipelineBoard)
    expect(wrapper.find('[data-testid="board-col-plan_review"] .k-count--signal').exists()).toBe(true)
    expect(wrapper.find('[data-testid="board-col-ready"] .k-count--signal').exists()).toBe(false)
    wrapper.unmount()
  })
})

describe('pipelineBoard — sortable prop threading', () => {
  it('passes sortable=true to backlog and ready', () => {
    const lists = shallowMount(PipelineBoard).findAllComponents(SortableTaskList)
    expect(lists[0].props('sortable')).toBe(true)
    expect(lists[1].props('sortable')).toBe(true)
  })

  it('passes sortable=false to plan_review, in_progress and done', () => {
    const lists = shallowMount(PipelineBoard).findAllComponents(SortableTaskList)
    expect(lists[2].props('sortable')).toBe(false)
    expect(lists[3].props('sortable')).toBe(false)
    expect(lists[4].props('sortable')).toBe(false)
  })
})

describe('pipelineBoard — column task ordering', () => {
  it('sorts non-sortable column tasks by updatedAt descending', () => {
    const older = makeTask('older', { currentStage: 'implementation', updatedAt: '2026-01-01T00:00:00Z' })
    const newer = makeTask('newer', { currentStage: 'implementation', updatedAt: '2026-06-01T00:00:00Z' })
    mockStageMap = { implementation: [older, newer] }

    const wrapper = shallowMount(PipelineBoard)
    const tasks = wrapper.findAllComponents(SortableTaskList)[3].props('tasks') as PipelineTask[]
    expect(tasks.map(t => t.id)).toEqual(['newer', 'older'])
    wrapper.unmount()
  })

  it('preserves rank order for sortable columns (does not re-sort by activity)', () => {
    const rankFirst = makeTask('rank-first', { currentStage: 'ready', rank: 100, updatedAt: '2026-01-01T00:00:00Z' })
    const rankSecond = makeTask('rank-second', { currentStage: 'ready', rank: 200, updatedAt: '2026-06-01T00:00:00Z' })
    mockStageMap = { ready: [rankFirst, rankSecond] }

    const wrapper = shallowMount(PipelineBoard)
    const tasks = wrapper.findAllComponents(SortableTaskList)[1].props('tasks') as PipelineTask[]
    expect(tasks.map(t => t.id)).toEqual(['rank-first', 'rank-second'])
    wrapper.unmount()
  })
})
