import { flushPromises, shallowMount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AgentSessionPane from './AgentSessionPane.vue'

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => [], body: null }))
  vi.stubGlobal('localStorage', { getItem: () => null, setItem: vi.fn(), removeItem: vi.fn() })
  vi.stubGlobal('requestIdleCallback', () => 0)
})
afterEach(() => vi.unstubAllGlobals())

function makeAgent(over: Record<string, unknown> = {}) {
  return {
    pid: 7,
    sessionId: 's-7',
    projectName: 'P',
    projectPath: '/p',
    status: 'idle',
    model: 'opus',
    costEstimate: 0,
    uptime: 0,
    liveInjectable: true,
    terminalAttachable: true,
    tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
    tasks: [],
    subagents: [],
    lastTools: [],
    ...over,
  } as any
}

const stubs = {
  AgentChatStream: { template: '<div data-testid="stub-stream"><slot name="subagents" /><slot /></div>' },
  SessionAsks: false,
  AgentTerminalModal: { props: ['open', 'pid'], template: '<div v-if="open" data-testid="stub-terminal" :data-pid="pid" />' },
}

describe('agentSessionPane terminal dialogs', () => {
  it('points at the terminal while a picker is open there, and opens it on request', async () => {
    const w = shallowMount(AgentSessionPane, { props: { agent: makeAgent() }, global: { stubs } })
    expect(w.get('[data-testid="terminal-dialog-notice"]').text()).toBe('')

    await w.setProps({ agent: makeAgent({ awaitingTerminalDialog: true }) })
    expect(w.find('[data-testid="stub-terminal"]').exists()).toBe(false)
    await w.get('[data-testid="terminal-dialog-open"]').trigger('click')
    expect(w.get('[data-testid="stub-terminal"]').attributes('data-pid')).toBe('7')
  })

  it('opens the terminal as soon as the prompt sends an interactive command to a live session', async () => {
    const w = shallowMount(AgentSessionPane, { props: { agent: makeAgent() }, global: { stubs } })
    w.findComponent({ name: 'PromptInput' }).vm.$emit('interactiveCommand')
    await flushPromises()
    expect(w.get('[data-testid="stub-terminal"]').attributes('data-pid')).toBe('7')
  })

  it('leaves the terminal closed for a tmux session, which has no attachable terminal, and says where to answer', async () => {
    const w = shallowMount(AgentSessionPane, { props: { agent: makeAgent({ terminalAttachable: false, awaitingTerminalDialog: true }) }, global: { stubs } })
    expect(w.get('[data-testid="terminal-dialog-notice"]').text()).toContain('Answer it there.')
    expect(w.find('[data-testid="terminal-dialog-open"]').exists()).toBe(false)
    w.findComponent({ name: 'PromptInput' }).vm.$emit('interactiveCommand')
    await flushPromises()
    expect(w.find('[data-testid="stub-terminal"]').exists()).toBe(false)
  })
})

describe('agentSessionPane waiting requests', () => {
  const mountPane = (over: Record<string, unknown>, props = {}) =>
    shallowMount(AgentSessionPane, { props: { agent: makeAgent(over), ...props }, global: { stubs } })

  it('ends the conversation with the question, answered by the shared component', () => {
    const w = mountPane({ heldQuestion: { id: 'q1', questions: [] } })
    expect(w.get('[data-testid="stub-stream"]').findComponent({ name: 'AgentQuestion' }).props('agent').heldQuestion.id).toBe('q1')
    expect(w.get('[data-testid="terminal-dialog-notice"]').text()).toBe('')
  })

  it('keeps showing what is asked while a subagent is open', async () => {
    const w = mountPane({ pendingPermissions: [{ id: 'p1', tool: 'Bash', pattern: 'rm -rf build' }] })
    w.findComponent({ name: 'SubAgentList' }).vm.$emit('open', { id: 'sub-1', type: 'Explore', status: 'active', tokensUsed: 0, durationSeconds: 0 })
    await flushPromises()
    expect(w.find('[data-testid="subagent-readonly"]').exists()).toBe(true)
    expect(w.get('[data-testid="agent-pending-permissions"]').text()).toContain('rm -rf build')
  })

  it('ends the conversation with every held permission', () => {
    const w = mountPane({ heldPermissions: [{ id: 'p1', tool: 'Bash' }, { id: 'p2', tool: 'Edit' }] })
    expect(w.get('[data-testid="stub-stream"]').findAllComponents({ name: 'HeldPermission' }).map((c: any) => c.props('request').id)).toEqual(['p1', 'p2'])
  })

  it('names the terminal for a prompt that nothing here holds', () => {
    expect(mountPane({ awaitingTerminalPermission: true }).get('[data-testid="terminal-dialog-notice"]').text()).toContain('Answer it in its terminal.')
  })

  it('leaves header, tasks and hook events to a caller that shows them itself', () => {
    const context = { tasks: [{ id: '1', subject: 'Ship it', status: 'pending' }], recentHookEvents: [{ type: 'Stop', at: '2026-01-01T00:00:00Z' }] }
    const shown = (w: ReturnType<typeof mountPane>) => ['agent-modal-metrics', 'agent-tasks', 'agent-hook-events'].filter(id => w.find(`[data-testid="${id}"]`).exists())
    expect(shown(mountPane(context))).toHaveLength(3)
    expect(shown(mountPane(context, { conversationOnly: true }))).toEqual([])
  })
})
