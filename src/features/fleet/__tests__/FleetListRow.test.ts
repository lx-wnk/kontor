import type { Agent } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from '@/composables/useToast'
import FleetListRow from '../FleetListRow.vue'
import { agentRow } from '../fleetRows'

const resolveAgent = vi.fn()
vi.mock('@/composables/usePermissionResolve', async () => {
  const { ref } = await import('vue')
  return { usePermissionResolve: () => ({ resolving: ref({}), resolveAgent }) }
})
vi.mock('@/composables/useToast', () => ({ toast: { error: vi.fn(), success: vi.fn(), info: vi.fn() } }))

function makeAgent(overrides: Partial<Agent> = {}): Agent {
  return {
    pid: 1,
    sessionId: 's1',
    provider: 'claude',
    projectName: 'kontor',
    projectPath: '/r',
    cwd: '/r',
    status: 'active',
    working: true,
    uptime: 1,
    lastActivity: new Date().toISOString(),
    lastTools: [],
    currentAction: 'Edit a.go',
    costEstimate: 4.12,
    sessionTitle: 'feat/x',
    tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
    tasks: [],
    subagents: [],
    ...overrides,
  } as unknown as Agent
}

beforeEach(() => vi.clearAllMocks())

describe('fleetListRow', () => {
  it('names the place, spawner and project as badges, the project only when asked to', async () => {
    const row = { ...agentRow(makeAgent({ spawnerName: 'Work' }), 5), offline: true }
    const wrapper = mount(FleetListRow, { props: { row, selected: false } })
    expect(wrapper.findAll('.k-row__meta .k-pill').map(p => p.text())).toEqual(['This Mac', 'Offline', 'Work'])
    await wrapper.setProps({ showProject: true })
    expect(wrapper.get('[data-testid="fleet-project"]').text()).toBe('Kontor')
    await wrapper.setProps({ row: { ...row, title: '' } })
    expect(wrapper.get('[data-testid="fleet-row-open"]').text()).toBe('Kontor')
    expect(wrapper.find('[data-testid="fleet-project"]').exists()).toBe(false)
  })

  it('shows the title without its project, doing, cost and the status word with a labelled dot', () => {
    const wrapper = mount(FleetListRow, { props: { row: agentRow(makeAgent(), 5), selected: false } })
    expect(wrapper.get('[data-testid="fleet-row-open"]').text()).toBe('feat/x')
    expect(wrapper.get('[data-testid="fleet-place"]').text()).toBe('This Mac')
    expect(wrapper.text()).toContain('Edit a.go')
    expect(wrapper.text()).toContain('$4.12')
    expect(wrapper.get('[data-testid="fleet-row-status"]').text()).toBe('Working')
    expect(wrapper.get('.k-dot').attributes('aria-label')).toBe('Working')
  })

  it('selects on click and marks the selected row for assistive technology', async () => {
    const wrapper = mount(FleetListRow, { props: { row: agentRow(makeAgent(), 5), selected: true } })
    expect(wrapper.attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="fleet-row-open"]').attributes('aria-current')).toBe('true')
    await wrapper.get('[data-testid="fleet-row-open"]').trigger('click')
    expect(wrapper.emitted('select')).toEqual([['s1']])
  })

  it('shows Allow and Deny instead of the status for a permission, and resolves in place', async () => {
    resolveAgent.mockResolvedValue(null)
    const agent = makeAgent({ pipelineTaskId: 't1', pendingPermissions: [{ id: 'p1' }] as Agent['pendingPermissions'] })
    const wrapper = mount(FleetListRow, { props: { row: agentRow(agent, 5), selected: false } })
    expect(wrapper.find('[data-testid="fleet-row-status"]').exists()).toBe(false)
    await wrapper.get('[data-testid="fleet-row-allow"]').trigger('click')
    await wrapper.get('[data-testid="fleet-row-deny"]').trigger('click')
    expect(resolveAgent.mock.calls.map(c => c[1])).toEqual(['granted', 'denied'])
    expect(wrapper.emitted('select')).toBeUndefined()
  })

  it('toasts a failed resolve', async () => {
    resolveAgent.mockResolvedValue('server said no')
    const agent = makeAgent({ pipelineTaskId: 't1', pendingPermissions: [{ id: 'p1' }] as Agent['pendingPermissions'] })
    const wrapper = mount(FleetListRow, { props: { row: agentRow(agent, 5), selected: false } })
    await wrapper.get('[data-testid="fleet-row-allow"]').trigger('click')
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('server said no')
  })

  it('shows an Answer button that selects the row for a question', async () => {
    const agent = makeAgent({ pendingQuestion: { question: 'Q' } as Agent['pendingQuestion'] })
    const wrapper = mount(FleetListRow, { props: { row: agentRow(agent, 5), selected: false } })
    await wrapper.get('[data-testid="fleet-row-action"]').trigger('click')
    expect(wrapper.text()).toContain('Answer')
    expect(wrapper.emitted('select')).toEqual([['s1']])
  })

  it('shows ? for a local row whose cost is unknown', () => {
    const wrapper = mount(FleetListRow, { props: { row: agentRow(makeAgent({ costUnknown: true }), 5), selected: false } })
    expect(wrapper.get('.fleet-cost').text()).toBe('?')
  })

  it('leaves the cost empty for a row without one', () => {
    const row = { ...agentRow(makeAgent(), 5), cost: null, costUnknown: false }
    expect(mount(FleetListRow, { props: { row, selected: false } }).get('.fleet-cost').text()).toBe('')
  })
})
