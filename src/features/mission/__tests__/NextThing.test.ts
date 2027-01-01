import type { NextThing as NextThingItem } from '../composables/useNextThing'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { usePairing } from '@/composables/usePairing'
import { runAction } from '@/composables/useRunAction'
import { useAgents, useCapabilityDecisions } from '@/features/agents'
import { resolvePermissionRequest } from '@/features/pipeline'
import { sendQuestionAnswer } from '@/utils/answerQuestion'
import NextThing from '../components/NextThing.vue'

vi.mock('@/composables/useRunAction', () => ({ runAction: vi.fn() }))
vi.mock('@/features/pipeline', () => ({ resolvePermissionRequest: vi.fn() }))
vi.mock('@/utils/answerQuestion', () => ({ sendQuestionAnswer: vi.fn() }))
vi.mock('@/features/agents', () => ({
  useCapabilityDecisions: vi.fn(),
  useAgents: vi.fn(),
  AgentTerminalModal: { props: { open: Boolean, pid: Number }, template: '<div v-if="open" data-testid="stub-terminal" :data-pid="pid" />' },
}))

const resolveCapability = vi.fn()
vi.mocked(useCapabilityDecisions).mockReturnValue({ resolvingIds: ref({}), resolve: resolveCapability })

beforeEach(() => {
  resolveCapability.mockClear()
  vi.mocked(useAgents).mockReturnValue({ agents: ref([]), selectAgent: vi.fn() } as never)
})

const stubs = {
  QuestionCard: {
    name: 'QuestionCard',
    props: ['detectedQuestion', 'disabled'],
    template: '<button data-testid="stub-question" :disabled="disabled" @click="!disabled && $emit(\'answer\', { mode: \'single\', index: 0 })" />',
  },
  ConfirmCard: { name: 'ConfirmCard', props: ['detectedConfirm', 'disabled'], template: '<div data-testid="stub-confirm" />' },
}

function mountNext(next: NextThingItem | null) {
  return mount(NextThing, { props: { next }, global: { stubs } })
}

const permission: NextThingItem = {
  kind: 'permission',
  key: 'permission:x',
  since: '2026-11-19T10:00:00Z',
  taskId: 't1',
  taskTitle: 'Fix the thing',
  projectName: 'Dashboard',
  stage: 'implementation',
  request: { id: 'r1', stageRunId: 'run', tool: 'Bash', pattern: 'task lint', requestedAt: '2026-09-18T12:00:00Z', resolvedAt: null, outcome: null } as never,
  title: 'Bash(task lint)',
  why: 'First because an agent is stopped until you answer.',
}

const capability: NextThingItem = {
  kind: 'capability',
  key: 'capability:x',
  since: '2026-11-19T10:00:00Z',
  taskId: '',
  taskTitle: '',
  projectName: '',
  stage: '',
  decision: { id: 'd1', capability: 'net.fetch', value: 'api.github.com', context: 'routine:nightly', reason: 'not granted', requestedAt: '2026-09-22T10:00:00Z' } as never,
  why: 'A run is paused until you allow or deny this capability.',
}

const question: NextThingItem = {
  kind: 'question',
  key: 'question:x',
  since: '2026-11-19T10:00:00Z',
  taskId: '',
  taskTitle: 'agent-dashboard',
  projectName: 'agent-dashboard',
  stage: '',
  pid: 4711,
  question: { header: 'Colour', question: 'Which colour?', multiSelect: false, options: [], typeSomethingIndex: 3, chatAboutIndex: 4 } as never,
  title: 'Which colour?',
  why: 'An agent asked you something and cannot go on until you reply.',
}

describe('nextThing', () => {
  it('offers the three decisions for a permission and no question card', () => {
    const w = mountNext(permission)
    expect(w.find('[data-testid="mission-decide-allow_once"]').exists()).toBe(true)
    expect(w.find('[data-testid="mission-decide-deny_once"]').exists()).toBe(true)
    expect(w.find('[data-testid="stub-question"]').exists()).toBe(false)
  })

  // The centre must not grow its own second way to answer an agent; it renders
  // the card the needs-you band renders.
  it('hands a question to the same card the band uses, with no decision buttons', () => {
    const w = mountNext(question)
    expect(w.find('[data-testid="stub-question"]').exists()).toBe(true)
    expect(w.find('[data-testid="mission-decide-allow_once"]').exists()).toBe(false)
  })

  it('renders the review screen when that is what the agent is holding', () => {
    const confirm = { ...question, question: undefined, confirm: { header: 'Ready to submit?', options: [] } as never }
    const w = mountNext(confirm)
    expect(w.find('[data-testid="stub-confirm"]').exists()).toBe(true)
    expect(w.find('[data-testid="stub-question"]').exists()).toBe(false)
  })

  // A question carries no stage, and a separator with nothing after it reads as
  // a truncated line rather than an absent field.
  it('leaves no dangling separator when there is no stage', () => {
    expect(mountNext(question).get('[data-testid="mission-context"]').text()).toBe('agent-dashboard')
    expect(mountNext(permission).get('[data-testid="mission-context"]').text()).toBe('Dashboard · implementation')
  })

  // Reuses the triage band's own resolve call — no second, incompatible way to answer.
  it('warns about hidden characters in a capability ask', () => {
    const hidden = { ...capability, decision: { ...capability.decision, hidden: true } as never }
    expect(mountNext(hidden).get('[data-testid="mission-capability-hidden"]').text()).toContain('hidden characters')
    expect(mountNext(capability).find('[data-testid="mission-capability-hidden"]').exists()).toBe(false)
  })

  it('shows the capability ask and resolves it the way the triage band does', async () => {
    vi.useFakeTimers()
    resolveCapability.mockResolvedValue({ outcome: 'applied' })
    const w = mountNext(capability)
    await vi.advanceTimersByTimeAsync(500)
    expect(w.get('h3').text()).toBe('net.fetch(api.github.com)')
    expect(w.get('[data-testid="mission-context"]').text()).toBe('routine:nightly')
    expect(w.get('[data-testid="mission-capability-reason"]').text()).toBe('not granted')

    await w.get('[data-testid="mission-capability-allow"]').trigger('click')
    expect(resolveCapability).toHaveBeenCalledWith('d1', 'allow')
    w.unmount()
    vi.useRealTimers()
  })

  // A truncated value/context must never read as complete — some operators only see this queue.
  it('marks a truncated value and context so a cut ask cannot look complete', () => {
    const truncated: NextThingItem = {
      ...capability,
      decision: { ...capability.decision, valueElided: 12, contextElided: 3 } as never,
    }
    const w = mountNext(truncated)
    const valueMark = w.get('[data-testid="mission-capability-value-elided"]')
    expect(valueMark.text()).toBe('… (12 characters cut off)')
    expect(valueMark.attributes('title')).toBe('12 characters cut off')
    const contextMark = w.get('[data-testid="mission-capability-context-elided"]')
    expect(contextMark.text()).toBe('… (3 characters cut off)')
    expect(contextMark.attributes('title')).toBe('3 characters cut off')
    w.unmount()
  })

  it('says nothing needs you in one faint line so the Kontor tile gets the height', () => {
    const w = mountNext(null)
    const calm = w.get('[data-testid="mission-calm"]')
    expect(calm.element.tagName).toBe('P')
    expect(calm.text()).toContain('Nothing needs you')
    expect(w.find('h3').exists()).toBe(false)
    expect(w.find('[data-testid="mission-next"]').exists()).toBe(false)
    w.unmount()
  })
})

// A stale click aimed at the request just resolved must not land on whatever
// the refresh puts in its place — see Security Minor 2.
describe('nextThing failed and finished', () => {
  it('applies Markdown to what the agent wrote, never to a call to approve', () => {
    const row = (next: Partial<NextThingItem>) => mount(NextThing, { props: { next: { ...permission, request: undefined, ...next }, variant: 'row' }, global: { stubs } }).get('[data-testid="mission-row-title"]')
    const text = '**Done**: `main` is green'
    expect(row({ kind: 'finished', title: text, agentText: text }).html()).toContain('<strong>Done</strong>: <code>main</code> is green')
    const call = 'Bash(rm *.log && ls *.md)'
    expect(row({ kind: 'blocked', title: call }).text()).toBe(call)
  })

  it.each(['failed', 'finished'] as const)('shows the %s title and opens the matching agent', async (kind) => {
    const selectAgent = vi.fn()
    const other = { sessionId: 's0' }
    const agent = { sessionId: 's1' }
    vi.mocked(useAgents).mockReturnValue({ agents: ref([other, agent]), selectAgent } as never)
    const w = mountNext({ kind, key: `${kind}:s1`, since: '2026-11-19T10:00:00Z', taskId: '', taskTitle: '', projectName: 'Dashboard', stage: '', sessionId: 's1', title: 'It ended', why: 'w' })
    expect(w.text()).toContain('It ended')
    await w.get('[data-testid="mission-open-agent"]').trigger('click')
    expect(selectAgent).toHaveBeenCalledWith(agent)
  })
})

describe('nextThing decision guard', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('disables the decision buttons for 500ms after the shown request changes, then re-enables them', async () => {
    vi.useFakeTimers()
    const w = mountNext(permission)
    await vi.advanceTimersByTimeAsync(500)
    expect(w.get('[data-testid="mission-decide-allow_once"]').attributes('disabled')).toBeUndefined()

    const next: NextThingItem = { ...permission, key: 'permission:r2', request: { ...permission.request, id: 'r2' } as never }
    await w.setProps({ next })
    expect(w.get('[data-testid="mission-decide-allow_once"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="mission-decide-allow_once"]').trigger('click')
    expect(resolvePermissionRequest).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(500)
    expect(w.get('[data-testid="mission-decide-allow_once"]').attributes('disabled')).toBeUndefined()
    await w.get('[data-testid="mission-decide-allow_once"]').trigger('click')
    expect(resolvePermissionRequest).toHaveBeenCalledWith('t1', 'r2', 'allow_once')
    w.unmount()
  })

  it('re-arms the guard when the card moves to another position in the list', async () => {
    vi.useFakeTimers()
    const w = mount(NextThing, { props: { next: permission, position: 0 }, global: { stubs } })
    await vi.advanceTimersByTimeAsync(500)
    expect(w.get('[data-testid="mission-decide-allow_once"]').attributes('disabled')).toBeUndefined()
    await w.setProps({ position: 1 })
    expect(w.get('[data-testid="mission-decide-allow_once"]').attributes('disabled')).toBeDefined()
    await vi.advanceTimersByTimeAsync(500)
    expect(w.get('[data-testid="mission-decide-allow_once"]').attributes('disabled')).toBeUndefined()
    w.unmount()
  })

  it('puts away only once the guard is released, and the handler path is blocked while armed', async () => {
    vi.useFakeTimers()
    vi.mocked(resolvePermissionRequest).mockClear()
    const w = mount(NextThing, { props: { next: permission, position: 0 }, global: { stubs } })
    const putAway = w.get('[data-testid="needs-you-put-away"]')
    expect(putAway.attributes('aria-label')).toBe('Ignore until the agent posts something new')
    expect(putAway.attributes('disabled')).toBeDefined()
    const decideButton = w.get('[data-testid="mission-decide-allow_once"]').element as HTMLButtonElement
    const putAwayButton = putAway.element as HTMLButtonElement
    putAwayButton.disabled = false
    decideButton.disabled = false
    putAwayButton.click()
    decideButton.click()
    await vi.advanceTimersByTimeAsync(0)
    expect(w.emitted('putAway')).toBeUndefined()
    expect(resolvePermissionRequest).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="needs-you-put-away"]').trigger('click')
    expect(w.emitted('putAway')).toHaveLength(1)
    w.unmount()
  })

  it('keeps an armed card armed when a refresh rebuilds the same item', async () => {
    vi.useFakeTimers()
    const w = mount(NextThing, { props: { next: permission, position: 0 }, global: { stubs } })
    await vi.advanceTimersByTimeAsync(500)
    await w.setProps({ next: { ...permission } })
    expect(w.get('[data-testid="mission-decide-allow_once"]').attributes('disabled')).toBeUndefined()
    w.unmount()
  })

  it('disables the answer controls for 500ms after the shown question changes, then sends', async () => {
    vi.useFakeTimers()
    const w = mountNext(question)
    await vi.advanceTimersByTimeAsync(500)
    expect(w.get('[data-testid="stub-question"]').attributes('disabled')).toBeUndefined()

    const next: NextThingItem = { ...question, key: 'question:4712', pid: 4712 }
    await w.setProps({ next })
    expect(w.get('[data-testid="stub-question"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="stub-question"]').trigger('click')
    expect(sendQuestionAnswer).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="stub-question"]').trigger('click')
    expect(sendQuestionAnswer).toHaveBeenCalledWith(4712, { mode: 'single', index: 0 })
    w.unmount()
  })

  it('disables the capability actions for 500ms after the shown decision changes, then sends', async () => {
    vi.useFakeTimers()
    resolveCapability.mockResolvedValue({ outcome: 'applied' })
    const w = mountNext(capability)
    await vi.advanceTimersByTimeAsync(500)
    expect(w.get('[data-testid="mission-capability-allow"]').attributes('disabled')).toBeUndefined()

    const next: NextThingItem = { ...capability, key: 'capability:d2', decision: { ...capability.decision, id: 'd2' } as never }
    await w.setProps({ next })
    expect(w.get('[data-testid="mission-capability-allow"]').attributes('disabled')).toBeDefined()
    await w.get('[data-testid="mission-capability-allow"]').trigger('click')
    expect(resolveCapability).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="mission-capability-allow"]').trigger('click')
    expect(resolveCapability).toHaveBeenCalledWith('d2', 'allow')
    w.unmount()
  })

  it('opens the session terminal for a picker held there, or says to answer it there', async () => {
    const dialog: NextThingItem = { kind: 'dialog', key: 'dialog:x', since: '2026-11-19T10:00:00Z', taskId: '', taskTitle: 'kontor', projectName: 'kontor', stage: '', pid: 9, terminalAttachable: true, title: 'A dialog is open in this session\'s terminal', why: 'w' }
    const w = mountNext(dialog)
    expect(w.find('[data-testid="stub-terminal"]').exists()).toBe(false)
    await w.get('[data-testid="mission-dialog-terminal"]').trigger('click')
    expect(w.get('[data-testid="stub-terminal"]').attributes('data-pid')).toBe('9')

    const tmux = mountNext({ ...dialog, terminalAttachable: false })
    expect(tmux.find('[data-testid="mission-dialog-terminal"]').exists()).toBe(false)
    expect(tmux.get('[data-testid="mission-dialog-tmux"]').text()).toContain('Answer the dialog there')
  })

  it('keeps an opened terminal while the item above it changes, until it is closed', async () => {
    const dialog: NextThingItem = { kind: 'dialog', key: 'dialog:x', since: '2026-11-19T10:00:00Z', taskId: '', taskTitle: 'kontor', projectName: 'kontor', stage: '', pid: 9, terminalAttachable: true, title: 't', why: 'w' }
    const w = mountNext(dialog)
    await w.get('[data-testid="mission-dialog-terminal"]').trigger('click')
    await w.setProps({ next: permission })
    expect(w.get('[data-testid="stub-terminal"]').attributes('data-pid')).toBe('9')
    await w.setProps({ next: null })
    expect(w.find('[data-testid="stub-terminal"]').exists()).toBe(true)
  })
})

// Zentrale and the dock list needs-you items as compact rows; the row must act through the same calls.
describe('nextThing row variant', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  function mountRow(next: NextThingItem) {
    return mount(NextThing, { props: { next, variant: 'row' }, global: { stubs } })
  }

  it('offers every permission decision the full card offers, and resolves through the same call', async () => {
    vi.useFakeTimers()
    vi.mocked(resolvePermissionRequest).mockClear()
    vi.mocked(resolvePermissionRequest).mockResolvedValue(undefined as never)
    const w = mountRow(permission)
    expect(w.get('[data-testid="mission-row-title"]').text()).toBe('Let this agent run Bash(task lint)?')
    expect(w.get('[data-testid="mission-decide-allow_routine"]').text()).toBe('Allow for this routine')
    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="mission-decide-allow_once"]').trigger('click')
    expect(resolvePermissionRequest).toHaveBeenCalledWith('t1', 'r1', 'allow_once')
    await w.get('[data-testid="mission-decide-allow_routine"]').trigger('click')
    expect(vi.mocked(resolvePermissionRequest).mock.calls.at(-1)).toEqual(['t1', 'r1', 'allow_routine'])
    await w.get('[data-testid="mission-decide-deny_once"]').trigger('click')
    expect(vi.mocked(resolvePermissionRequest).mock.calls.at(-1)).toEqual(['t1', 'r1', 'deny_once'])
  })

  it('opens the session behind a permission', async () => {
    const w = mountRow({ ...permission, opens: 'session' })
    const open = w.get('[data-testid="mission-open"]')
    expect(open.text()).toBe('Open session')
    await open.trigger('click')
    expect(w.emitted('open')).toEqual([['t1']])
  })

  // The row sits on gold (signal-soft); ink-mute drops under 4.5:1 there in the dark themes.
  it('sets its secondary text in ink-soft, never ink-mute, on the gold surface', () => {
    const w = mountRow(capability)
    for (const id of ['mission-context', 'mission-capability-reason']) {
      const cls = w.get(`[data-testid="${id}"]`).classes()
      expect(cls).toContain('text-fg-soft')
      expect(cls).not.toContain('text-fg-mute')
    }
  })

  it('shows why a capability was asked for', () => {
    const w = mountRow(capability)
    expect(w.get('[data-testid="mission-capability-reason"]').text()).toBe('not granted')
  })

  it('keeps the question card behind Answer', async () => {
    const w = mountRow(question)
    const answer = w.get('[data-testid="mission-answer"]')
    expect(answer.attributes('aria-expanded')).toBe('false')
    expect(w.find('[data-testid="stub-question"]').exists()).toBe(false)
    await answer.trigger('click')
    expect(answer.attributes('aria-expanded')).toBe('true')
    expect(w.find('[data-testid="stub-question"]').exists()).toBe(true)
  })

  it('opens a plan for review through the open event', async () => {
    const w = mountRow({ ...permission, kind: 'plan', key: 'plan:t1', request: undefined, title: 'Ship it' })
    await w.get('[data-testid="mission-open"]').trigger('click')
    expect(w.emitted('open')).toEqual([['t1']])
    expect(w.get('[data-testid="mission-open"]').text()).toBe('Review plan')
  })
})

describe('a pipeline task that stopped', () => {
  const failed: NextThingItem = {
    kind: 'task_failed',
    key: 'task:t1',
    since: '2026-12-26T09:00:00Z',
    taskId: 't1',
    taskTitle: 'Ship it',
    projectName: 'Repo',
    stage: 'Finalization',
    title: 'Ship it',
    detail: 'Failed: git push failed',
    action: 'retry',
    why: 'w',
  }
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  for (const variant of ['row', undefined] as const) {
    it(`shows the reason and retries through the existing action (${variant ?? 'full'})`, async () => {
      vi.mocked(runAction).mockReset().mockResolvedValue()
      const w = mount(NextThing, { props: { next: failed, variant }, global: { stubs } })
      expect(w.get('[data-testid="mission-detail"]').text()).toBe('Failed: git push failed')
      expect(w.get('[data-testid="needs-you-put-away"]').attributes('aria-label')).toBe('Ignore until the task stops again')
      await w.get('[data-testid="mission-task-action"]').trigger('click')
      expect(runAction).not.toHaveBeenCalled() // still guarded
      await vi.advanceTimersByTimeAsync(500)
      await w.get('[data-testid="mission-task-action"]').trigger('click')
      expect(runAction).toHaveBeenCalledWith('t1', 'retry')
      expect(w.emitted('resolved')).toHaveLength(1)
      await w.get('[data-testid="mission-open"]').trigger('click')
      expect(w.emitted('open')).toEqual([['t1']])
      w.unmount()
    })
  }

  it('says why when the server refuses, and offers only Open task without an action', async () => {
    vi.mocked(runAction).mockReset().mockRejectedValue(new Error('task could not progress'))
    const w = mount(NextThing, { props: { next: failed, variant: 'row' }, global: { stubs } })
    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="mission-task-action"]').trigger('click')
    await vi.advanceTimersByTimeAsync(0)
    expect(w.get('[data-testid="mission-problem"]').text()).toBe('task could not progress')
    expect(w.emitted('resolved')).toBeUndefined()
    await w.setProps({ next: { ...failed, action: undefined } })
    expect(w.find('[data-testid="mission-task-action"]').exists()).toBe(false)
    expect(w.get('[data-testid="mission-open"]').text()).toBe('Open task')
    w.unmount()
  })
})

describe('an agent stopped at a permission prompt', () => {
  const held = (id: string, over = {}) => ({ id, tool: 'Bash', pattern: 'npm publish', requestedAt: '2026-12-26T09:00:00Z', ...over })
  const blocked: NextThingItem = {
    kind: 'blocked',
    key: 'blocked:s1',
    since: '2026-12-26T09:00:00Z',
    taskId: '',
    taskTitle: 'Repo',
    projectName: 'Repo',
    stage: '',
    sessionId: 's1',
    held: held('h1'),
    title: 'Bash(npm publish)',
    why: 'w',
  }
  const fetchMock = vi.fn()
  beforeEach(() => {
    vi.useFakeTimers()
    usePairing().paired.value = true
    fetchMock.mockReset().mockResolvedValue({ ok: true, status: 200 })
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  for (const variant of ['row', undefined] as const) {
    it(`answers the held call, and guards the one that takes its place (${variant ?? 'full'})`, async () => {
      const w = mount(NextThing, { props: { next: blocked, variant }, global: { stubs } })
      await vi.advanceTimersByTimeAsync(500)
      await w.get('[data-testid="held-allow"]').trigger('click')
      await vi.advanceTimersByTimeAsync(0)
      expect(JSON.parse(fetchMock.mock.calls[0]![1].body)).toEqual({ id: 'h1', decision: 'allow' })
      await w.setProps({ next: { ...blocked, held: held('h2') } })
      await w.get('[data-testid="held-allow"]').trigger('click')
      expect(fetchMock).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(500)
      await w.get('[data-testid="held-deny"]').trigger('click')
      await vi.advanceTimersByTimeAsync(0)
      expect(JSON.parse(fetchMock.mock.calls[1]![1].body)).toEqual({ id: 'h2', decision: 'deny' })
      w.unmount()
    })

    it(`offers no Allow against the user's own deny rule (${variant ?? 'full'})`, () => {
      const w = mount(NextThing, { props: { next: { ...blocked, held: held('h1', { deniedBy: 'Bash(npm *)' }) }, variant }, global: { stubs } })
      expect(w.find('[data-testid="held-allow"]').exists()).toBe(false)
      expect(w.find('[data-testid="held-deny"]').exists()).toBe(true)
      w.unmount()
    })

    it(`only opens the agent when the prompt is in its terminal (${variant ?? 'full'})`, async () => {
      const selectAgent = vi.fn()
      const a = { sessionId: 's1' }
      vi.mocked(useAgents).mockReturnValue({ agents: ref([a]), selectAgent } as never)
      const w = mount(NextThing, { props: { next: { ...blocked, held: undefined }, variant }, global: { stubs } })
      expect(w.find('[data-testid="held-allow"]').exists()).toBe(false)
      expect(w.find('[data-testid="held-deny"]').exists()).toBe(false)
      await w.get('[data-testid="mission-open-agent"]').trigger('click')
      expect(selectAgent).toHaveBeenCalledWith(a)
      w.unmount()
    })
  }
})

describe('later and ignore', () => {
  const mail: NextThingItem = {
    ...permission,
    kind: 'mail',
    key: 'mail:m1',
    request: undefined,
    stage: '',
    title: 'Send “Your offer” to client@example.com?',
    mail: { id: 'm1', taskId: 't1', application: 'work', draftRef: { account: 'me' }, status: 'pending', content: { from: 'me@example.com' }, requestedAt: permission.since } as never,
  }
  const mailStubs = { ...stubs, MailApproval: { template: '<div data-testid="mail-body" />' } }

  beforeEach(() => {
    // A Tuesday.
    vi.useFakeTimers({ now: new Date(2026, 11, 29, 20, 0) })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it.each(['row', 'full'] as const)('brings an item back at the chosen time (%s)', async (variant) => {
    const w = mount(NextThing, { props: { next: permission, variant }, global: { stubs } })
    await w.get('[data-testid="needs-you-later"]').trigger('click')
    expect(w.find('[data-testid="needs-you-later-choice"]').exists()).toBe(false) // still guarded
    await vi.advanceTimersByTimeAsync(500)
    await w.get('[data-testid="needs-you-later"]').trigger('click')
    const choices = w.findAll('[data-testid="needs-you-later-choice"]')
    expect(choices.map(c => c.text())).toEqual(['In 1 hour', 'Tomorrow, 9:00', 'Monday, 9:00'])
    await choices[1].trigger('click')
    expect(w.emitted('putAway')).toEqual([[new Date(2026, 11, 30, 9).toISOString()]])
    expect(w.find('[data-testid="needs-you-later"]').exists()).toBe(true)
  })

  it.each(['row', 'full'] as const)('starts a mail folded and says what ignoring it means (%s)', async (variant) => {
    const w = mount(NextThing, { props: { next: mail, variant }, global: { stubs: mailStubs } })
    expect(w.find('[data-testid="mail-body"]').exists()).toBe(false)
    expect(w.get('[data-testid="mission-mail-from"]').text()).toBe('From me@example.com')
    expect(w.get('[data-testid="needs-you-put-away"]').attributes('aria-label')).toContain('stays unsent')
    await w.get('[data-testid="mission-mail-read"]').trigger('click')
    expect(w.find('[data-testid="mail-body"]').exists()).toBe(true)
  })

  it('has no later for what is only finished', () => {
    const w = mount(NextThing, { props: { next: { ...permission, kind: 'finished', key: 'finished:s1' }, variant: 'row' }, global: { stubs } })
    expect(w.find('[data-testid="needs-you-later"]').exists()).toBe(false)
    expect(w.get('[data-testid="needs-you-put-away"]').text()).toBe('Put away')
  })

  it('labels a card with its kind, origin and a priority worth a word', async () => {
    const w = mount(NextThing, { props: { next: { ...mail, priority: 'high' }, variant: 'row' }, global: { stubs: mailStubs } })
    expect(w.get('[data-testid="mission-kind"]').text()).toBe('Mail')
    expect(w.findAll('[data-testid="mission-origin"]').map(o => o.text())).toEqual(['work · me', 'Dashboard'])
    expect(w.get('[data-testid="mission-priority"]').text()).toBe('High priority')
    await w.setProps({ next: { ...mail, priority: 'medium' } })
    expect(w.find('[data-testid="mission-priority"]').exists()).toBe(false)
  })
})
