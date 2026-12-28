import type { CloudAccount, CloudSessionView, RemoteCloudAccount, RemoteCloudSession } from '@/features/cloud'
import type { Agent, Spawner } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, nextTick, ref, shallowRef } from 'vue'
import { fleetFocusKey } from '@/composables/crossLinks'
import { fleetSessionOpen } from '@/composables/needsYouPlacement'
import { NEEDS_YOU, NEEDS_YOU_LOAD } from '@/composables/openTask'
import { useViewState } from '@/composables/useViewState'
import FleetView from '../FleetView.vue'

const state = vi.hoisted(() => ({
  refetch: vi.fn(),
  refetchAccounts: vi.fn(),
  refreshAccounts: vi.fn(),
  refetchRemote: vi.fn(),
  refreshRemote: vi.fn(),
}))

const agents = shallowRef<Agent[]>([])
const sessions = shallowRef<CloudSessionView[]>([])
const accounts = shallowRef<CloudAccount[]>([])
const remoteAccounts = shallowRef<RemoteCloudAccount[]>([])
const spawners = shallowRef<Spawner[]>([])
const agentsLoading = ref(false)
const accountsLoading = ref(false)
const sessionsError = ref<string | null>(null)
const accountsError = ref<string | null>(null)
const remoteError = ref<string | null>(null)
const showArchived = ref(false)
const remoteLoaded = ref(true)

vi.mock('@/features/agents', () => ({
  useAgents: () => ({ agents, pendingCapabilityDecisions: ref([]), isLoading: agentsLoading, dismissAgent: vi.fn() }),
  AgentTriageBand: { name: 'AgentTriageBand', props: ['agents', 'hideAllClear'], template: '<div data-testid="triage-band" />' },
}))
vi.mock('@/features/cloud', async () => ({
  useCloudSessions: () => ({ sessions, error: sessionsError, refetch: state.refetch }),
  useCloudAccounts: () => ({ accounts, isLoading: accountsLoading, error: accountsError, refetch: state.refetchAccounts, refresh: state.refreshAccounts }),
  useRemoteCloudSessions: () => ({ accounts: remoteAccounts, loaded: remoteLoaded, error: remoteError, showArchived, refetch: state.refetchRemote, refresh: state.refreshRemote }),
  CloudStartForm: { name: 'CloudStartForm', template: '<form data-testid="start-form" />' },
}))
vi.mock('@/composables/useSpawners', () => ({ useSpawners: () => ({ spawners }) }))

const stubs = {
  AutoApprovingStrip: { template: '<div />' },
  ChannelScriptCallout: { template: '<div />' },
  FleetDetail: { name: 'FleetDetail', props: ['row'], emits: ['close'], template: '<aside data-testid="fleet-detail"><button data-testid="stub-close" @click="$emit(\'close\')" />{{ row.key }}</aside>' },
  FleetImportForm: { template: '<form data-testid="import-form" />' },
}

function makeAgent(sessionId: string, overrides: Partial<Agent> = {}): Agent {
  return {
    pid: Number(sessionId.replace(/\D/g, '')) || 1,
    sessionId,
    provider: 'claude',
    projectName: 'kontor',
    projectPath: '/repo/kontor',
    cwd: '/repo/kontor',
    status: 'active',
    working: true,
    uptime: 60,
    lastActivity: new Date().toISOString(),
    currentAction: 'Edit a.go',
    lastTools: [],
    costEstimate: 1,
    tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
    tasks: [],
    subagents: [],
    ...overrides,
  } as unknown as Agent
}

function makeSession(id: string, overrides: Partial<CloudSessionView> = {}): CloudSessionView {
  return {
    id,
    sessionId: `session_${id}`,
    url: `https://claude.ai/code/session_${id}`,
    spawnerId: 'sp1',
    title: `Cloud ${id}`,
    origin: 'started',
    lastMessage: '',
    lastMessageAt: null,
    lastError: '',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function makeRemote(id: string, overrides: Partial<RemoteCloudSession> = {}): RemoteCloudSession {
  return {
    id,
    url: `https://claude.ai/code/${id}`,
    title: `Remote ${id}`,
    status: 'idle',
    environmentKind: 'anthropic_cloud',
    connectionStatus: '',
    lifecycleStatus: 'active',
    workerStatus: '',
    origin: '',
    repository: '',
    branch: '',
    model: '',
    lastEventAt: '2026-12-18T10:00:00Z',
    updatedAt: '2026-12-18T10:00:00Z',
    createdAt: '2026-12-18T09:00:00Z',
    unread: false,
    pinned: false,
    ...overrides,
  }
}

const account: CloudAccount = { configDir: '/home/a/.claude', spawners: [{ id: 'sp1', name: 'Claude Code' }], auth: null, ready: true, loginHint: 'claude auth login' }

function mountView() {
  return mount(FleetView, { props: { bandAgents: [], permissionItems: [], focusedSessionId: null }, global: { stubs }, attachTo: document.body })
}

const question = { header: 'h', question: 'Which?', multiSelect: false, options: [{ index: 1, label: 'A' }], typeSomethingIndex: 2, chatAboutIndex: 3 }

beforeEach(() => {
  vi.clearAllMocks()
  agents.value = []
  sessions.value = []
  accounts.value = [account]
  remoteAccounts.value = []
  spawners.value = []
  agentsLoading.value = false
  accountsLoading.value = false
  sessionsError.value = null
  accountsError.value = null
  remoteError.value = null
  showArchived.value = false
  remoteLoaded.value = true
  fleetFocusKey.value = null
  const view = useViewState()
  view.dashboardProject.value = 'all'
  view.dashboardSpawner.value = 'all'
  view.dashboardSort.value = 'latest'
  view.setDashboardGroup('none')
})

afterEach(() => {
  document.body.innerHTML = ''
})

describe('fleetView list', () => {
  beforeEach(() => {
    agents.value = [makeAgent('a1'), makeAgent('a2', { working: true, pendingQuestion: question as Agent['pendingQuestion'] })]
    sessions.value = [makeSession('c1')]
    remoteAccounts.value = [{ configDir: account.configDir, more: false, sessions: [makeRemote('rc1', { environmentKind: 'bridge' }), makeRemote('c1x')] }]
  })

  it('lists local, remote-control and cloud sessions in one list with their where-labels', () => {
    const wrapper = mountView()
    const rows = wrapper.findAll('[data-testid="fleet-row"]')
    expect(rows).toHaveLength(5)
    const wheres = wrapper.findAll('[data-testid="fleet-place"]').map(w => w.text())
    expect(wheres.filter(w => w === 'This Mac')).toHaveLength(2)
    expect(wheres).toContain('Remote control')
    expect(wheres.filter(w => w.startsWith('Cloud'))).toHaveLength(2)
    wrapper.unmount()
  })

  it('shows a count on every chip and filters by the pressed one', async () => {
    const wrapper = mountView()
    const count = (id: string) => wrapper.get(`[data-testid="fleet-chip-${id}"]`).text()
    expect(count('all')).toContain('5')
    expect(count('needsYou')).toContain('1')
    expect(count('mac')).toContain('2')
    expect(count('remote')).toContain('1')
    expect(count('cloud')).toContain('2')

    await wrapper.get('[data-testid="fleet-chip-needsYou"]').trigger('click')
    expect(wrapper.get('[data-testid="fleet-chip-needsYou"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.findAll('[data-testid="fleet-row"]')).toHaveLength(1)

    await wrapper.get('[data-testid="fleet-chip-remote"]').trigger('click')
    expect(wrapper.findAll('[data-testid="fleet-row"]').map(r => r.attributes('data-key'))).toEqual(['rc1'])
    wrapper.unmount()
  })

  it('gives the Needs you count the signal style only while something waits', () => {
    const wrapper = mountView()
    expect(wrapper.get('[data-testid="fleet-chip-needsYou"] .k-count').classes()).toContain('k-count--signal')
    wrapper.unmount()
  })

  it('offers Show all when a chip empties a list that has rows', async () => {
    agents.value = [makeAgent('a1')]
    sessions.value = []
    remoteAccounts.value = []
    const wrapper = mountView()
    await wrapper.get('[data-testid="fleet-chip-cloud"]').trigger('click')
    expect(wrapper.find('[data-testid="fleet-row"]').exists()).toBe(false)
    await wrapper.get('[data-testid="fleet-show-all"]').trigger('click')
    expect(wrapper.findAll('[data-testid="fleet-row"]')).toHaveLength(1)
    wrapper.unmount()
  })

  it('narrows by search across project, title, where and doing', async () => {
    const wrapper = mountView()
    await wrapper.get('[data-testid="toolbar-search"]').setValue('cloud c1')
    expect(wrapper.findAll('[data-testid="fleet-row"]').map(r => r.attributes('data-key'))).toEqual(['session_c1'])
    wrapper.unmount()
  })

  it('finds a session by its path, last output, session id or machine', async () => {
    agents.value = [makeAgent('a1', { projectPath: '/srv/zebra', lastOutput: 'compiling widgets' } as Partial<Agent>), makeAgent('a2', { machine: 'build-box' } as Partial<Agent>)]
    const wrapper = mountView()
    const keys = async (q: string) => {
      await wrapper.get('[data-testid="toolbar-search"]').setValue(q)
      return wrapper.findAll('[data-testid="fleet-row"]').map(r => r.attributes('data-key'))
    }
    expect(await keys('zebra')).toEqual(['a1'])
    expect(await keys('widgets')).toEqual(['a1'])
    expect(await keys('a2')).toEqual(['a2'])
    expect(await keys('build-box')).toEqual(['a2'])
    wrapper.unmount()
  })

  it('groups under labelled headings', async () => {
    useViewState().setDashboardGroup('status')
    const wrapper = mountView()
    await nextTick()
    const headings = wrapper.findAll('h3').map(h => h.text())
    expect(headings.some(h => h.startsWith('Needs you'))).toBe(true)
    expect(headings.some(h => h.startsWith('Idle'))).toBe(true)
    wrapper.unmount()
  })

  it('shows the empty state without any session', () => {
    agents.value = []
    sessions.value = []
    remoteAccounts.value = []
    const wrapper = mountView()
    expect(wrapper.get('[data-testid="empty-state"]').text()).toContain('No sessions yet')
    wrapper.unmount()
  })
})

describe('fleetView detail', () => {
  beforeEach(() => {
    agents.value = [makeAgent('a1'), makeAgent('a2')]
  })

  it('gives the session the page, not a dialog, and brings the list back with focus on the row', async () => {
    const wrapper = mountView()
    const list = wrapper.get<HTMLElement>('.fleet__main').element
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(false)
    await wrapper.findAll('[data-testid="fleet-row-open"]')[1]!.trigger('click')
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(true)
    expect(list.style.display).toBe('none')
    expect(fleetSessionOpen.value).toBe(true)
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

    await wrapper.get('[data-testid="stub-close"]').trigger('click')
    await nextTick()
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(false)
    expect(list.style.display).toBe('')
    expect(fleetSessionOpen.value).toBe(false)
    expect(document.activeElement).toBe(wrapper.findAll('[data-testid="fleet-row-open"]')[1]!.element)
    wrapper.unmount()
  })

  it('switches between the listed sessions without going back', async () => {
    const wrapper = mountView()
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('click')
    const rows = () => wrapper.findAll('[data-testid="fleet-switch"] button')
    expect(rows().map(r => r.attributes('aria-current'))).toEqual(['true', undefined])
    await rows()[1]!.trigger('click')
    expect(rows().map(r => r.attributes('aria-current'))).toEqual([undefined, 'true'])
    expect(wrapper.get('[data-testid="fleet-detail"]').text()).toContain(wrapper.findAll('[data-testid="fleet-row"]')[1]!.attributes('data-key')!)
    wrapper.unmount()
  })

  it('finds the list where it was left', async () => {
    const main = document.createElement('div')
    main.id = 'main-content'
    document.body.append(main)
    const wrapper = mountView()
    main.scrollTop = 420
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('click')
    main.scrollTop = 0
    await wrapper.get('[data-testid="stub-close"]').trigger('click')
    expect(main.scrollTop).toBe(420)
    wrapper.unmount()
    main.remove()
  })

  it('closes the detail with Escape wherever focus is in the view', async () => {
    const wrapper = mountView()
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('click')
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('keydown', { key: 'Escape' })
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('honours fleetFocusKey: shows the session whatever the filters hide, then clears the key', async () => {
    agents.value = [makeAgent('a1'), makeAgent('a2', { projectName: 'other', projectPath: '/repo/other' })]
    useViewState().dashboardProject.value = 'kontor'
    fleetFocusKey.value = 'a2'
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[data-testid="fleet-detail"]').text()).toContain('a2')
    expect(useViewState().dashboardProject.value).toBe('kontor')
    expect(fleetFocusKey.value).toBeNull()
    wrapper.unmount()
  })

  it('applies the saved project filter again once the cross-linked session is removed', async () => {
    agents.value = [makeAgent('a1'), makeAgent('a2', { projectName: 'other', projectPath: '/repo/other' })]
    useViewState().dashboardProject.value = 'kontor'
    fleetFocusKey.value = 'a2'
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.findAll('[data-testid="fleet-row"]')).toHaveLength(2)
    await wrapper.getComponent({ name: 'FleetDetail' }).vm.$emit('removed')
    await flushPromises()
    expect(wrapper.findAll('[data-testid="fleet-row"]').map(x => x.attributes('data-key'))).toEqual(['a1'])
    wrapper.unmount()
  })

  it('keeps Escape inside the prompt or a send box from closing the session', async () => {
    const wrapper = mountView()
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('click')
    const box = document.createElement('textarea')
    wrapper.get('[data-testid="fleet-view"]').element.appendChild(box)
    await box.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await nextTick()
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('keeps an Escape another control already handled from closing the session', async () => {
    const wrapper = mountView()
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('click')
    const event = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    event.preventDefault()
    wrapper.get('[data-testid="stub-close"]').element.dispatchEvent(event)
    await nextTick()
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('moves focus to the next row when the open session is removed', async () => {
    const wrapper = mountView()
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('click')
    const next = wrapper.findAll('[data-testid="fleet-row"]')[1]!.attributes('data-key')
    agents.value = [agents.value[1]!]
    await wrapper.getComponent({ name: 'FleetDetail' }).vm.$emit('removed')
    await flushPromises()
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(false)
    expect(document.activeElement).toBe(wrapper.get(`[data-key="${next}"] [data-testid="fleet-row-open"]`).element)
    wrapper.unmount()
  })

  it('honours a fleetFocusKey that is set after mount', async () => {
    const wrapper = mountView()
    fleetFocusKey.value = 'a1'
    await flushPromises()
    expect(wrapper.get('[data-testid="fleet-detail"]').text()).toContain('a1')
    wrapper.unmount()
  })

  it('keeps a fleetFocusKey for a remote-only session until the remote list has loaded', async () => {
    remoteLoaded.value = false
    fleetFocusKey.value = 'session_later'
    const wrapper = mountView()
    await flushPromises()
    expect(fleetFocusKey.value).toBe('session_later')
    remoteAccounts.value = [{ configDir: account.configDir, more: false, sessions: [makeRemote('session_later')] }]
    remoteLoaded.value = true
    await flushPromises()
    expect(wrapper.get('[data-testid="fleet-detail"]').text()).toContain('session_later')
    wrapper.unmount()
  })

  it('lets go of a fleetFocusKey that names nothing once everything has loaded', async () => {
    fleetFocusKey.value = 'missing'
    const wrapper = mountView()
    await flushPromises()
    expect(fleetFocusKey.value).toBeNull()
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('drops the detail when the session disappears', async () => {
    const wrapper = mountView()
    await wrapper.findAll('[data-testid="fleet-row-open"]')[0]!.trigger('click')
    wrapper.get<HTMLElement>('[data-testid="fleet-detail"] button').element.focus()
    agents.value = []
    await nextTick()
    await nextTick()
    expect(wrapper.find('[data-testid="fleet-detail"]').exists()).toBe(false)
    expect(document.activeElement).toBe(wrapper.get('[data-testid="fleet-list"]').element)
    wrapper.unmount()
  })
})

describe('fleetView cloud controls', () => {
  it('opens the start form and the import form from the toolbar, one at a time', async () => {
    const wrapper = mountView()
    await wrapper.get('[data-testid="fleet-new-cloud"]').trigger('click')
    expect(wrapper.find('[data-testid="start-form"]').exists()).toBe(true)
    await wrapper.get('[data-testid="fleet-import-link"]').trigger('click')
    expect(wrapper.find('[data-testid="start-form"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="import-form"]').exists()).toBe(true)
    await wrapper.get('[data-testid="fleet-import-link"]').trigger('click')
    expect(wrapper.find('[data-testid="import-form"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('points to the import form from the Cloud chip', async () => {
    const wrapper = mountView()
    await wrapper.get('[data-testid="fleet-chip-cloud"]').trigger('click')
    expect(wrapper.get('[data-testid="fleet-cloud-notice"]').text()).toContain('started or imported')
    wrapper.unmount()
  })

  it('refetches the remote list when archived sessions are switched on', async () => {
    const wrapper = mountView()
    await wrapper.get('[data-testid="cloud-show-archived"]').setValue(true)
    expect(showArchived.value).toBe(true)
    expect(state.refetchRemote).toHaveBeenCalledOnce()
    wrapper.unmount()
  })

  it('refreshes accounts, sessions and claude.ai together, and disables the button meanwhile', async () => {
    let resolve!: () => void
    state.refreshAccounts.mockReturnValue(new Promise<void>(r => (resolve = r)))
    const wrapper = mountView()
    await wrapper.get('[data-testid="cloud-refresh"]').trigger('click')
    expect(wrapper.get('[data-testid="cloud-refresh"]').text()).toBe('Refreshing…')
    expect(wrapper.get('[data-testid="cloud-refresh"]').attributes('disabled')).toBeDefined()
    expect(state.refetch).toHaveBeenCalledOnce()
    expect(state.refreshRemote).toHaveBeenCalledOnce()
    resolve()
    await flushPromises()
    expect(wrapper.get('[data-testid="cloud-refresh"]').text()).toBe('Refresh')
    wrapper.unmount()
  })

  it('announces load errors as alerts', () => {
    sessionsError.value = 'HTTP 500'
    accountsError.value = 'HTTP 502'
    remoteError.value = 'HTTP 503'
    const wrapper = mountView()
    expect(wrapper.get('[data-testid="sessions-error"]').attributes('role')).toBe('alert')
    expect(wrapper.get('[data-testid="accounts-error"]').text()).toContain('HTTP 502')
    expect(wrapper.get('[data-testid="remote-error"]').text()).toContain('HTTP 503')
    wrapper.unmount()
  })

  it('shows the sign-in command for an account that is not signed in, and an account error', () => {
    accounts.value = [
      { ...account, ready: false },
      { ...account, configDir: '/home/b/.claude', ready: false, error: 'lookup failed' },
    ]
    const wrapper = mountView()
    const notices = wrapper.findAll('[data-testid="fleet-account-notice"]')
    expect(notices[0]!.text()).toContain('claude auth login')
    expect(notices[1]!.text()).toBe('.claude: lookup failed')
    expect(notices[1]!.attributes('role')).toBe('alert')
    expect(notices[1]!.get('[title]').attributes('title')).toBe('/home/b/.claude')
    wrapper.unmount()
  })

  it('shows an account error once, even when the session list reports it too', () => {
    const missing = 'the claude CLI is not on PATH'
    accounts.value = [
      { ...account, configDir: '', ready: false, error: missing, errorCode: 'claude_not_found' },
      { ...account, configDir: '/home/a/.claude-work', ready: false, error: missing, errorCode: 'claude_not_found' },
    ]
    remoteAccounts.value = [
      { configDir: '', more: false, sessions: [], error: missing, errorCode: 'claude_not_found' },
      { configDir: '/home/a/.claude-work', more: false, sessions: [], error: missing, errorCode: 'claude_not_found' },
    ]
    const wrapper = mountView()
    const text = wrapper.findAll('[data-testid="fleet-account-notice"]').map(n => n.text())
    const hint = 'Kontor can\'t find the claude CLI. Install Claude Code, or start Kontor once from a terminal.'
    expect(text).toEqual([`Default account: ${hint}`, `.claude-work: ${hint}`])
    wrapper.unmount()
  })

  it('does not repeat the remote "not signed in" error under the sign-in notice', () => {
    accounts.value = [{ ...account, ready: false }]
    remoteAccounts.value = [{ configDir: account.configDir, more: false, sessions: [], error: 'not signed in with claude.ai' }]
    const wrapper = mountView()
    const notices = wrapper.findAll('[data-testid="fleet-account-notice"]')
    expect(notices).toHaveLength(1)
    expect(notices[0]!.text()).toContain('claude auth login')
    wrapper.unmount()
  })

  it('mentions that claude.ai holds more sessions, and shows a per-account list error', () => {
    remoteAccounts.value = [
      { configDir: '/a', more: true, sessions: [] },
      { configDir: '/b', more: false, sessions: [], error: 'started inside a Claude Code session' },
    ]
    const wrapper = mountView()
    const notices = wrapper.findAll('[data-testid="fleet-account-notice"]')
    expect(notices.map(n => n.text())).toEqual(['a: claude.ai holds more sessions than Kontor read.', 'b: started inside a Claude Code session'])
    expect(notices.map(n => n.attributes('role'))).toEqual([undefined, 'alert'])
    wrapper.unmount()
  })
})

describe('fleetView account lookups', () => {
  it('refetches the cached accounts once per unknown spawner, never with refresh', async () => {
    accounts.value = []
    sessions.value = [makeSession('1', { spawnerId: 'ghost' })]
    const wrapper = mountView()
    await flushPromises()
    expect(state.refetchAccounts).toHaveBeenCalledOnce()
    sessions.value = [makeSession('1', { spawnerId: 'ghost' }), makeSession('2', { spawnerId: 'ghost' })]
    await flushPromises()
    expect(state.refetchAccounts).toHaveBeenCalledOnce()
    expect(state.refreshAccounts).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('waits for the accounts to load before looking up a spawner', async () => {
    accountsLoading.value = true
    accounts.value = []
    sessions.value = [makeSession('1', { spawnerId: 'ghost' })]
    const wrapper = mountView()
    await flushPromises()
    expect(state.refetchAccounts).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})

describe('the all-clear claim', () => {
  const retry = vi.fn()
  const claim = async (things: object[], state: string) => {
    const w = mount(FleetView, {
      props: { bandAgents: [], permissionItems: [], focusedSessionId: null },
      global: { stubs, provide: { [NEEDS_YOU as symbol]: computed(() => things), [NEEDS_YOU_LOAD as symbol]: { state: ref(state), retry } } },
    })
    const line = w.find('[data-testid="triage-not-clear"]')
    const button = w.find('[data-testid="triage-retry"]')
    if (button.exists())
      await button.trigger('click')
    const out = [w.getComponent({ name: 'AgentTriageBand' }).props('hideAllClear'), line.exists() ? line.text().replace(/\s+/g, ' ') : null]
    w.unmount()
    return out
  }
  const failed = { kind: 'task_failed', key: 'task:t1', taskId: 't1' }

  it('is left to the band only when the whole needs-you list is loaded and empty', async () => {
    expect(await claim([], 'ready')).toEqual([false, null])
    expect(await claim([failed], 'ready')).toEqual([true, null])
    expect(await claim([], 'loading')).toEqual([true, 'Checking what needs you…'])
    expect(retry).not.toHaveBeenCalled()
  })

  it('gives way to the failure and a way to try again, unless the strip above says so', async () => {
    const text = 'Could not load everything that may need you. Try again'
    expect(await claim([], 'failed')).toEqual([true, text])
    expect(retry).toHaveBeenCalledOnce()
    expect(await claim([{ kind: 'blocked', key: 'blocked:s1', taskId: '' }], 'failed')).toEqual([true, text])
    expect(await claim([failed], 'failed')).toEqual([true, null])
  })
})
