import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { runAction } from '@/composables/useRunAction'
import TaskNextStep from '@/features/pipeline/components/task/TaskNextStep.vue'
import { TaskActionsKey, TaskConceptKey, TaskDetailsKey, TaskRefKey } from '@/features/pipeline/composables/taskModalContext'

const agents = ref<unknown[]>([])
vi.mock('@/features/agents', () => ({ useAgents: () => ({ agents }) }))
vi.mock('@/composables/useRunAction', async original => ({ ...await original<object>(), runAction: vi.fn() }))
vi.mock('@/features/pipeline/composables/usePipelineConfig', () => ({ usePipelineConfig: () => ({ isRetryQueued: () => false }) }))
vi.mock('@/features/pipeline/components/task/TaskPendingRequests.vue', () => ({ default: { template: '<div data-testid="requests" />' } }))

const mails = ref<unknown[]>([])
vi.mock('@/composables/usePendingMails', async original => ({ ...await original<object>(), usePendingMails: () => ({ mails, state: ref('ready') }) }))

const on = (...actions: string[]) => actions.map(action => ({ action, enabled: true, primary: false }))

function mountBar(over: Record<string, unknown> = {}, pending: unknown[] = []) {
  const onCancelClick = vi.fn()
  const additionalPrompt = ref('')
  const w = mount(TaskNextStep, {
    attachTo: document.body,
    global: {
      stubs: { MailApproval: { template: '<div data-testid="mail-body" />' } },
      provide: {
        [TaskRefKey as symbol]: ref({ id: 't1', currentStage: 'implementation', latestStageRunStatus: 'awaiting_user', availableActions: on('resume', 'hold', 'cancel'), ...over }),
        [TaskDetailsKey as symbol]: { isActing: ref(false), actionError: ref(null), actionSuccess: ref(null), pendingRequests: ref(pending), latestRunError: ref(null), handleAction: (fn: () => unknown) => fn() },
        [TaskActionsKey as symbol]: { additionalPrompt, analysisInfo: ref(null), cancelConfirm: ref(false), completeConfirm: ref(false), slashCommands: ref([]), onCancelClick, onCompleteClick: vi.fn(), onAnalyze: vi.fn(), onSlashSelect: vi.fn() },
        [TaskConceptKey as symbol]: { readyToApprove: ref(false) },
      },
    },
  })
  return { w, onCancelClick }
}

describe('taskNextStep', () => {
  beforeEach(() => {
    agents.value = []
    mails.value = []
    vi.mocked(runAction).mockClear()
  })

  it('opens the running session, with resuming as the alternative', async () => {
    const agent = { sessionId: 's1', pipelineTaskId: 't1', status: 'waiting' }
    agents.value = [agent]
    const { w } = mountBar()
    expect(w.get('[data-testid="task-step-secondary"]').text()).toBe('Resume')
    await w.get('[data-testid="task-step-primary"]').trigger('click')
    expect(w.emitted('openSession')).toEqual([[agent]])
  })

  it('sends the instruction along with a resume', async () => {
    const { w } = mountBar()
    await w.get('textarea').setValue('  keep the old names ')
    await w.get('[data-testid="task-step-primary"]').trigger('click')
    expect(runAction).toHaveBeenCalledWith('t1', 'resume', { additionalPrompt: 'keep the old names' })
  })

  it('starts a mail folded, under its subject and recipient', async () => {
    mails.value = [{ id: 'm1', taskId: 't1', application: 'work', content: { subject: 'Your offer', to: 'client@example.com' } }]
    const { w } = mountBar()
    const mail = w.get('[data-testid="task-mail"]')
    expect(mail.get('summary').text()).toContain('Your offer')
    expect(w.find('[data-testid="mail-body"]').exists()).toBe(false)
    ;(mail.element as HTMLDetailsElement).open = true
    await mail.trigger('toggle')
    await vi.waitFor(() => expect(w.find('[data-testid="mail-body"]').exists()).toBe(true))
  })

  it('shows permission requests instead of a button', () => {
    const { w } = mountBar({}, [{ id: 'p1' }])
    expect(w.find('[data-testid="requests"]').exists()).toBe(true)
    expect(w.find('[data-testid="task-step-primary"]').exists()).toBe(false)
  })

  it('keeps the menu open for the second click of Cancel, and Esc closes only the menu', async () => {
    const { w, onCancelClick } = mountBar()
    await w.get('[data-testid="task-more"]').trigger('click')
    await w.findAll('[data-testid="task-more-menu"] button').find(b => b.text().startsWith('Cancel'))!.trigger('click')
    expect(onCancelClick).toHaveBeenCalledOnce()
    const escaped = vi.fn()
    document.body.addEventListener('keydown', escaped, { once: true })
    await w.get('[data-testid="task-more-menu"]').trigger('keydown', { key: 'Escape' })
    expect(w.find('[data-testid="task-more-menu"]').exists()).toBe(false)
    expect(escaped).not.toHaveBeenCalled()
  })
})
