import type { Agent } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { shallowRef } from 'vue'
import { fleetFocusKey, noteFocusPath } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { useViewState } from '@/composables/useViewState'
import FleetDetail from '../FleetDetail.vue'
import { agentRow, cloudRows } from '../fleetRows'

const resolveAgent = vi.fn()
const dismissAgent = vi.fn()
const selectAgent = vi.fn()
const bySession = shallowRef(new Map<string, Array<{ path: string, sessionId: string, kind: 'read' | 'wrote', atMs: number }>>())

vi.mock('@/features/agents', () => ({
  useAgents: () => ({ dismissAgent, selectAgent }),
  AgentControls: { name: 'AgentControls', props: ['agent'], template: '<div data-testid="agent-controls" />' },
  AgentSessionPane: { name: 'AgentSessionPane', props: ['agent', 'conversationOnly'], data: () => ({ changedFiles: ['src/utils/money.ts'] }), template: '<div data-testid="session-pane">{{ agent.sessionId }}</div>' },
  tasksLabel: (tasks: unknown[]) => `Tasks: ${tasks.length}`,
}))
vi.mock('@/features/knowhow/noteRefs', () => ({ useNoteRefs: () => ({ bySession }) }))
vi.mock('@/features/settings', () => ({ useHooksBridge: () => ({ bridge: shallowRef({ permissions: true, hooks: 'installed' }) }) }))
vi.mock('@/composables/usePermissionResolve', async () => {
  const { ref } = await import('vue')
  return { usePermissionResolve: () => ({ resolving: ref({}), resolveAgent }) }
})
vi.mock('@/composables/useToast', () => ({ toast: { error: vi.fn(), success: vi.fn(), info: vi.fn() } }))
vi.mock('@/features/cloud', async () => ({
  isCloudUrl: (await import('@/features/cloud/cloudUrl')).isCloudUrl,
  sendMessage: vi.fn(),
  removeSession: vi.fn(),
  importSession: vi.fn(),
}))

function makeAgent(overrides: Partial<Agent> = {}): Agent {
  return {
    pid: 7,
    sessionId: 'sess-1',
    provider: 'claude',
    projectName: 'kontor',
    projectPath: '/repo/kontor',
    cwd: '/repo/kontor',
    status: 'active',
    working: true,
    uptime: 600,
    lastActivity: new Date().toISOString(),
    sessionTitle: 'feat/x',
    lastTools: [],
    costEstimate: 2.5,
    model: 'claude-sonnet-4',
    tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
    tasks: [],
    subagents: [],
    ...overrides,
  } as unknown as Agent
}

function mountDetail(row: ReturnType<typeof agentRow>) {
  return mount(FleetDetail, { props: { row }, global: { stubs: { FleetCloudActions: { template: '<div data-testid="cloud-actions" />' } } } })
}

beforeEach(() => {
  vi.clearAllMocks()
  bySession.value = new Map()
  useKontorDock().detach('sess-1')
  noteFocusPath.value = null
  fleetFocusKey.value = null
})

describe('fleetDetail for a local agent', () => {
  it('shows the title, status word, badges and facts including cost', () => {
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    expect(wrapper.get('[data-testid="fleet-detail-title"]').text()).toBe('feat/x')
    expect(wrapper.findAll('.fleet-badges .k-pill').map(p => p.text())).toEqual(['Working', 'This Mac', 'Kontor'])
    expect(wrapper.get('[data-testid="fleet-detail-status"]').text()).toBe('Working')
    const facts = wrapper.get('[data-testid="fleet-detail-facts"]').text()
    expect(facts).toContain('$2.50')
    expect(facts).toContain('Sonnet 4')
  })

  it('opens the session in a window of its own', async () => {
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    await wrapper.get('[data-testid="fleet-detail-window"]').trigger('click')
    expect(selectAgent.mock.calls[0]![0]).toMatchObject({ sessionId: makeAgent().sessionId })
  })

  it('shows ? as the cost of an agent whose cost is unknown', () => {
    const wrapper = mountDetail(agentRow(makeAgent({ costUnknown: true }), 5))
    expect(wrapper.get('[data-testid="fleet-detail-facts"]').text()).toContain('?')
  })

  it('moves focus to its heading when it opens', () => {
    const wrapper = mount(FleetDetail, { props: { row: agentRow(makeAgent(), 5) }, attachTo: document.body, global: { stubs: { FleetCloudActions: { template: '<div />' } } } })
    expect(document.activeElement).toBe(wrapper.get('h2').element)
    wrapper.unmount()
  })

  it('offers the controls that interrupt and stop the agent', () => {
    expect(mountDetail(agentRow(makeAgent(), 5)).findComponent({ name: 'AgentControls' }).props('agent').sessionId).toBe('sess-1')
  })

  it('shows the conversation without a second header, and the tasks and changed files beside it', async () => {
    const wrapper = mountDetail(agentRow(makeAgent({ tasks: [{ id: '1', subject: 'Ship it', status: 'pending' }] as Agent['tasks'] }), 5))
    await flushPromises()
    expect(wrapper.get('[data-testid="session-pane"]').text()).toBe('sess-1')
    expect(wrapper.getComponent({ name: 'AgentSessionPane' }).props('conversationOnly')).not.toBeUndefined()
    expect(wrapper.get('[data-testid="fleet-detail-tasks"]').text()).toContain('Ship it')
    expect(wrapper.get('[data-testid="fleet-detail-files"]').text()).toContain('money.ts')
  })

  it('names every icon button', () => {
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    const icons = wrapper.findAll('.k-btn--icon')
    expect(icons.map(b => b.attributes('aria-label'))).toEqual(['Back to all sessions', 'Ask Kontor session', 'Open in window', 'Details'])
    expect(icons.every(b => b.attributes('title') === b.attributes('aria-label'))).toBe(true)
  })

  it('closes the open details with Escape before the page', async () => {
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    const info = wrapper.get('[data-testid="fleet-detail-info"]')
    await info.trigger('click')
    expect(info.attributes('aria-expanded')).toBe('true')
    const escape = () => new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    const first = escape()
    wrapper.get('h2').element.dispatchEvent(first)
    await flushPromises()
    expect(info.attributes('aria-expanded')).toBe('false')
    expect(first.defaultPrevented).toBe(true)
    const second = escape()
    wrapper.get('h2').element.dispatchEvent(second)
    expect(second.defaultPrevented).toBe(false)
  })

  it('lists the notes the agent used once each, as written when it did both, and opens one', async () => {
    bySession.value = new Map([['sess-1', [
      { path: 'Projects/plan.md', sessionId: 'sess-1', kind: 'wrote', atMs: 3 },
      { path: 'Projects/plan.md', sessionId: 'sess-1', kind: 'read', atMs: 2 },
      { path: 'Lessons/x.md', sessionId: 'sess-1', kind: 'read', atMs: 1 },
    ]]])
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    const links = wrapper.findAll('[data-testid="fleet-detail-knowhow"] button')
    expect(links.map(l => l.text())).toEqual(['plan.mdWrote', 'x.mdRead'])
    await links[0]!.trigger('click')
    expect(noteFocusPath.value).toBe('Projects/plan.md')
    expect(useViewState().activeView.value).toBe('knowhow')
  })

  it('says No notes yet without references', () => {
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    expect(wrapper.get('[data-testid="fleet-detail-knowhow"]').text()).toContain('No notes yet')
  })

  it('attaches the agent to the Kontor session and opens the dock', async () => {
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    await wrapper.get('[data-testid="fleet-detail-ask"]').trigger('click')
    const dock = useKontorDock()
    expect(dock.context.value).toContainEqual({ kind: 'agent', id: 'sess-1', label: 'Kontor · feat/x' })
    expect(dock.open.value).toBe(true)
    dock.hide()
  })

  it('offers Allow and Deny for a permission the pipeline resolves', async () => {
    resolveAgent.mockResolvedValue(null)
    const agent = makeAgent({ pipelineTaskId: 't1', pendingPermissions: [{ id: 'p1' }] as Agent['pendingPermissions'] })
    const wrapper = mountDetail(agentRow(agent, 5))
    await wrapper.get('[data-testid="fleet-detail-allow"]').trigger('click')
    await wrapper.get('[data-testid="fleet-detail-deny"]').trigger('click')
    expect(resolveAgent.mock.calls.map(c => c[1])).toEqual(['granted', 'denied'])
  })

  it('offers no Allow without a resolvable permission', () => {
    expect(mountDetail(agentRow(makeAgent(), 5)).find('[data-testid="fleet-detail-allow"]').exists()).toBe(false)
  })

  it('leaves a held prompt to the session pane, which answers it by its own id', () => {
    const held = { id: 'h1', tool: 'Bash', requestedAt: '2026-12-26T09:00:00Z' }
    const wrapper = mountDetail(agentRow(makeAgent({ heldPermissions: [held] }), 5))
    expect(wrapper.find('[data-testid="fleet-detail-allow"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="fleet-detail-session"]').exists()).toBe(true)
  })

  it('dismisses a finished agent and closes', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true }))
    const wrapper = mountDetail(agentRow(makeAgent({ status: 'finished', working: false }), 5))
    await wrapper.get('[data-testid="fleet-detail-dismiss"]').trigger('click')
    await flushPromises()
    expect(dismissAgent).toHaveBeenCalledWith(7)
    expect(wrapper.emitted('close')).toHaveLength(1)
    vi.unstubAllGlobals()
  })

  it('closes with the close button', async () => {
    const wrapper = mountDetail(agentRow(makeAgent(), 5))
    await wrapper.get('[data-testid="fleet-detail-close"]').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})

describe('fleetDetail for a cloud session', () => {
  const session = {
    id: 'c1',
    sessionId: 'session_c1',
    url: 'https://claude.ai/code/session_c1',
    spawnerId: 'sp1',
    title: 'Cloud one',
    origin: 'started' as const,
    lastMessage: '',
    lastMessageAt: null,
    lastError: '',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
  }

  it('links to claude.ai, has no cost fact and no session pane', () => {
    const [row] = cloudRows([session], [], [])
    const wrapper = mountDetail(row!)
    const link = wrapper.get('[data-testid="fleet-detail-open-cloud"]')
    expect(link.attributes('href')).toBe(session.url)
    expect(link.attributes('rel')).toBe('noopener')
    expect(wrapper.get('[data-testid="fleet-detail-facts"]').text()).not.toContain('Cost')
    expect(wrapper.find('[data-testid="session-pane"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="cloud-actions"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="agent-controls"]').exists()).toBe(false)
  })

  it('renders no link for a url outside https://claude.ai/code/', () => {
    const [row] = cloudRows([{ ...session, url: 'javascript:alert(1)' }], [], [])
    expect(mountDetail(row!).find('[data-testid="fleet-detail-open-cloud"]').exists()).toBe(false)
  })
})
