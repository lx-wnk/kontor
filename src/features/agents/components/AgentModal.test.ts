import type { Agent } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

import AgentModal from './AgentModal.vue'

vi.mock('@/features/agents/composables/useAgentIdentity', () => ({
  useAgentIdentity: () => ({ getIdentity: () => ({ emoji: '🤖' }) }),
}))

const baseAgent: Agent = {
  pid: 1234,
  sessionId: 'sess-1',
  provider: 'claude',
  projectPath: '/home/user/my-project',
  projectName: 'my-project',
  cwd: '/home/user/my-project',
  entrypoint: 'cli',
  status: 'active',
  uptime: 60,
  lastActivity: '2026-01-01T00:00:00Z',
  lastTools: [{ name: 'Read', detail: 'src/main.ts' }],
  tasks: [],
  subagents: [],
  tokenUsage: { inputTokens: 0, outputTokens: 0, cacheCreationTokens: 0, cacheReadTokens: 0 },
  costEstimate: 0,
  cacheCreationCostEstimate: 0,
  cacheReadCostEstimate: 0,
  healthScore: 80,
  conversationTurns: 0,
  toolCounts: {},
  channelAvailable: false,
  working: false,
  permissionsBypassed: false,
  convergenceAlert: false,
  meta: null,
}

const stubs = {
  AppModal: { template: '<div><slot /></div>' },
  AgentChatStream: { name: 'AgentChatStream', template: '<div><slot name="subagents" /><slot /></div>' },
  CrossLinkBanner: true,
  MachineBadge: true,
  PromptInput: { name: 'PromptInput', template: '<div />', methods: { focus() {} } },
  SubAgentList: true,
  TaskList: true,
  AppBadge: true,
  AgentTerminal: true,
}

function mountModal(agent: Agent = baseAgent) {
  return mount(AgentModal, { props: { agent }, global: { stubs } })
}

describe('agentModal subagent transcript', () => {
  const subagent = {
    id: '33333333-3333-3333-3333-333333333333',
    type: 'subagent',
    status: 'completed',
    currentAction: '',
    sessionFile: '/tmp/x.jsonl',
    tokensUsed: 0,
    durationSeconds: 0,
    latestOutput: '',
  }

  function mountWithSubagent() {
    return mount(AgentModal, {
      props: { agent: { ...baseAgent, subagents: [subagent] } as Agent },
      global: { stubs: { ...stubs, SubAgentList: false, PromptInput: { name: 'PromptInput', template: '<div />', methods: { focus() {} } } } },
    })
  }

  it('opens the subagent transcript in place of the session transcript', async () => {
    const w = mountWithSubagent()
    expect(w.find('[data-testid="subagent-transcript"]').exists()).toBe(false)

    await w.get('[data-testid="subagent-open"]').trigger('click')
    expect(w.get('[data-testid="subagent-transcript"]').attributes('session-id')).toBe(subagent.id)
  })

  it('returns to the session transcript', async () => {
    const w = mountWithSubagent()
    await w.get('[data-testid="subagent-open"]').trigger('click')
    await w.get('[data-testid="subagent-back"]').trigger('click')
    expect(w.find('[data-testid="subagent-transcript"]').exists()).toBe(false)
  })

  // The input used to sit outside both branches: it stayed bound to the parent
  // while a subagent transcript was on screen, so typing there answered the
  // wrong session.
  it('takes the reply box away while a subagent transcript is shown', async () => {
    const w = mountWithSubagent()
    expect(w.findComponent({ name: 'PromptInput' }).exists()).toBe(true)

    await w.get('[data-testid="subagent-open"]').trigger('click')
    expect(w.findComponent({ name: 'PromptInput' }).exists()).toBe(false)
    expect(w.get('[data-testid="subagent-readonly"]').text()).toContain('no channel of its own')

    await w.get('[data-testid="subagent-back"]').trigger('click')
    expect(w.findComponent({ name: 'PromptInput' }).exists()).toBe(true)
    expect(w.find('[data-testid="subagent-readonly"]').exists()).toBe(false)
  })

  it('names the subagent kind and what it spent', async () => {
    const w = mount(AgentModal, {
      props: { agent: { ...baseAgent, subagents: [{ ...subagent, type: 'Explore', tokensUsed: 12500, durationSeconds: 3725 }] } as Agent },
      global: { stubs: { ...stubs, SubAgentList: false, PromptInput: { name: 'PromptInput', template: '<div />', methods: { focus() {} } } } },
    })
    await w.get('[data-testid="subagent-open"]').trigger('click')

    const metrics = w.get('[data-testid="subagent-metrics"]').text()
    expect(metrics).toContain('12.5k')
    expect(metrics).toContain('1h 2m')
  })

  // The modal is reused across agents; a stale subagent would open on the wrong session.
  it('drops the open subagent when the modal switches agents', async () => {
    const w = mountWithSubagent()
    await w.get('[data-testid="subagent-open"]').trigger('click')

    await w.setProps({ agent: { ...baseAgent, sessionId: 'other-session', subagents: [] } as Agent })
    expect(w.find('[data-testid="subagent-transcript"]').exists()).toBe(false)
  })
})

describe('agentModal controls', () => {
  it('offers to stop the agent it shows', () => {
    expect(mountModal().find('[data-testid="agent-stop"]').exists()).toBe(true)
  })

  it('stays open when Escape closes the question on top of it', async () => {
    const wrapper = mount(AgentModal, { props: { agent: baseAgent }, global: { stubs: { ...stubs, AppModal: false } }, attachTo: document.body })
    document.querySelector<HTMLElement>('[data-testid="agent-stop"]')!.click()
    await flushPromises()
    document.querySelector('[data-testid="agent-stop-keep"]')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    expect(document.querySelector('[data-testid="agent-stop-keep"]')).toBeNull()
    expect(wrapper.emitted('close')).toBeUndefined()
    wrapper.unmount()
  })
})

describe('agentModal session context', () => {
  const withContext = {
    ...baseAgent,
    tasks: [{ subject: 'Ship it', status: 'in_progress' }],
    subagents: [],
  } as unknown as Agent

  // Folded lines of the conversation itself: no drawer, and no box with a scroll of its own.
  it('folds the tasks into the conversation', () => {
    const w = mount(AgentModal, { props: { agent: withContext }, global: { stubs: { ...stubs, TaskList: false } } })
    const fold = w.get('details[data-testid="agent-tasks"]')
    expect(fold.get('summary').text()).toBe('Tasks, 0 of 1 done')
    expect(fold.text()).toContain('Ship it')
  })

  it('folds nothing when the agent has no context', () => {
    const w = mountModal({ ...baseAgent, lastTools: [], tasks: [], subagents: [], recentHookEvents: [] } as unknown as Agent)
    expect(w.find('details').exists()).toBe(false)
  })

  it('offers the token breakdown from the header instead of a token table', async () => {
    const w = mountModal()
    expect(w.findComponent({ name: 'MetricsPopover' }).exists()).toBe(false)
    await w.get('[data-testid="agent-modal-metrics"]').trigger('click')
    expect(w.findComponent({ name: 'MetricsPopover' }).exists()).toBe(true)
  })

  // xterm mounts only on demand: a picker on screen or an interactive command opens it.
  it('mounts no terminal up front', () => {
    const w = mountModal({ ...baseAgent, liveInjectable: true, terminalAttachable: true })
    expect(w.findComponent({ name: 'AgentTerminalModal' }).props('open')).toBe(false)
  })
})

describe('agentModal delivery tracking', () => {
  afterEach(() => vi.unstubAllGlobals())

  // The modal is reused across agents; a send tracked on agent A must not show
  // as delivered on agent B.
  it('does not carry a tracked send over to the next agent', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, json: async () => ({}) })))
    const w = mount(AgentModal, {
      props: { agent: { ...baseAgent, liveInjectable: true } },
      global: {
        stubs: {
          ...stubs,
          PromptInput: false,
          AgentChatStream: { name: 'AgentChatStream', props: ['trackedMessages'], template: '<div />', methods: { scrollToBottom() {} } },
        },
      },
    })
    const trackedOnStream = () => w.findComponent({ name: 'AgentChatStream' }).props('trackedMessages')

    await w.get('textarea').setValue('yes')
    await w.get('textarea').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(trackedOnStream()).toHaveLength(1)

    await w.setProps({ agent: { ...baseAgent, pid: 5678, sessionId: 'sess-2', liveInjectable: true } })
    expect(trackedOnStream()).toHaveLength(0)
  })
})
