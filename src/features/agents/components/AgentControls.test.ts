import type { Agent } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/composables/useToast'
import AgentControls from './AgentControls.vue'

vi.mock('@/composables/useToast', () => ({ toast: { error: vi.fn(), success: vi.fn(), info: vi.fn() } }))

const base = {
  pid: 7,
  sessionId: 'sess-1',
  provider: 'claude',
  projectName: 'my-repo',
  cwd: '/repo/my-repo',
  sessionTitle: 'fix login',
  status: 'active',
  working: true,
  liveInjectable: true,
} as unknown as Agent

const fetchMock = vi.fn()

function mountControls(over: Partial<Agent> = {}) {
  return mount(AgentControls, {
    props: { agent: { ...base, ...over } as Agent },
    global: { stubs: { AppModal: { props: ['open'], template: '<div v-if="open" role="dialog"><slot /></div>' } } },
    attachTo: document.body,
  })
}

function shown(w: ReturnType<typeof mountControls>) {
  return ['agent-interrupt', 'agent-stop', 'agent-interrupt-why'].filter(id => w.find(`[data-testid="${id}"]`).exists())
}

beforeEach(() => {
  vi.clearAllMocks()
  fetchMock.mockResolvedValue({ ok: true, json: async () => ({ ok: true }) })
  vi.stubGlobal('fetch', fetchMock)
})
afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

describe('agentControls: what is offered', () => {
  it.each<[string, Partial<Agent>, string[]]>([
    ['a working session Kontor can type into', {}, ['agent-interrupt', 'agent-stop']],
    ['a working session in a terminal of its own', { liveInjectable: false }, ['agent-stop', 'agent-interrupt-why']],
    ['a session without a turn', { working: false }, ['agent-stop']],
    ['a session without a turn, in a terminal of its own', { working: false, liveInjectable: false }, ['agent-stop']],
    ['the Kontor session, which has its own End', { managedBy: 'kontor' }, ['agent-interrupt']],
    ['a pipeline agent', { managedBy: 'pipeline', pipelineTaskId: 't1' }, ['agent-stop']],
    ['a session resumed by hand after its task ended', { pipelineTaskId: 't1' }, ['agent-interrupt', 'agent-stop']],
    ['a session on another machine', { machine: 'nas' }, []],
    ['a finished session', { status: 'finished', working: false }, []],
    ['another provider', { provider: 'codex' }, []],
    ['a Claude Code helper process', { internalProcess: true }, []],
  ])('%s', (_, over, want) => {
    expect(shown(mountControls(over))).toEqual(want)
  })
})

describe('agentControls: interrupt', () => {
  it('acts at once and keeps the focus when its button goes', async () => {
    const w = mountControls()
    const button = w.get('[data-testid="agent-interrupt"]')
    expect(button.attributes('aria-label')).toBe('Interrupt fix login')
    await button.trigger('click')
    await flushPromises()
    expect(fetchMock).toHaveBeenCalledExactlyOnceWith('/api/agents/7/interrupt', expect.objectContaining({ method: 'POST', body: JSON.stringify({ sessionId: 'sess-1' }) }))
    expect(document.activeElement).toBe(w.get('[data-testid="agent-stop"]').element)
  })

  it('shows why it failed', async () => {
    fetchMock.mockResolvedValue({ ok: false, status: 502, json: async () => ({ error: 'no pane' }) })
    await mountControls().get('[data-testid="agent-interrupt"]').trigger('click')
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('no pane')
  })
})

describe('agentControls: stop', () => {
  async function openDialog(over: Partial<Agent> = {}) {
    const w = mountControls(over)
    await w.get('[data-testid="agent-stop"]').trigger('click')
    return w
  }

  it('asks once, naming the session, its folder and what stays', async () => {
    const w = await openDialog()
    expect(fetchMock).not.toHaveBeenCalled()
    const text = w.get('[data-testid="agent-stop-dialog"]').text()
    expect(text).toContain('fix login')
    expect(text).toContain('/repo/my-repo')
    expect(text).toContain('resume it from History')

    await w.get('[data-testid="agent-stop-keep"]').trigger('click')
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('stops the session and closes', async () => {
    const w = await openDialog()
    await w.get('[data-testid="agent-stop-confirm"]').trigger('click')
    await flushPromises()
    expect(fetchMock).toHaveBeenCalledExactlyOnceWith('/api/agents/7/stop', expect.objectContaining({ body: JSON.stringify({ sessionId: 'sess-1' }) }))
    expect(w.find('[role="dialog"]').exists()).toBe(false)
  })

  it('keeps the dialog open with the reason when the session does not end', async () => {
    fetchMock.mockResolvedValue({ ok: false, status: 409, json: async () => ({ error: 'still running after 5s' }) })
    const w = await openDialog()
    await w.get('[data-testid="agent-stop-confirm"]').trigger('click')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe('still running after 5s')
    expect(w.get('[data-testid="agent-stop-confirm"]').text()).toBe('Stop session')
  })

  it('cancels the task of a pipeline agent instead', async () => {
    const w = await openDialog({ managedBy: 'pipeline', pipelineTaskId: 't1', pipelineTaskTitle: 'Add login' })
    expect(w.get('[data-testid="agent-stop-dialog"]').text()).toContain('Add login')
    await w.get('[data-testid="agent-stop-confirm"]').trigger('click')
    await flushPromises()
    expect(fetchMock.mock.calls.map(c => c[0])).toEqual(['/api/tasks/t1/cancel'])
  })

  it('offers to cancel the task when only the server knows the session belongs to one', async () => {
    fetchMock.mockResolvedValueOnce({ ok: false, status: 409, json: async () => ({ error: 'works on a task', taskId: 't9' }) })
    const w = await openDialog()
    await w.get('[data-testid="agent-stop-confirm"]').trigger('click')
    await flushPromises()
    expect(w.get('[data-testid="agent-stop-confirm"]').text()).toBe('Cancel task')
    await w.get('[data-testid="agent-stop-confirm"]').trigger('click')
    await flushPromises()
    expect(fetchMock.mock.calls.map(c => c[0])).toEqual(['/api/agents/7/stop', '/api/tasks/t9/cancel'])
  })
})
