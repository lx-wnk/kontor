import type { CloudSessionView } from '@/features/cloud'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import FleetCloudActions from '../FleetCloudActions.vue'
import { cloudRows } from '../fleetRows'

const state = vi.hoisted(() => ({ sendMessage: vi.fn(), removeSession: vi.fn(), importSession: vi.fn() }))
vi.mock('@/features/cloud', () => state)

function makeSession(id: string, overrides: Partial<CloudSessionView> = {}): CloudSessionView {
  return {
    id,
    sessionId: `session_${id}`,
    url: `https://claude.ai/code/session_${id}`,
    spawnerId: 'sp1',
    title: `Session ${id}`,
    origin: 'imported',
    lastMessage: '',
    lastMessageAt: null,
    lastError: '',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

const trackedRow = (overrides: Partial<CloudSessionView> = {}) => cloudRows([makeSession('1', overrides)], [], [])[0]!
const mountTracked = (overrides: Partial<CloudSessionView> = {}) => mount(FleetCloudActions, { props: { row: trackedRow(overrides) }, attachTo: document.body })

beforeEach(() => {
  vi.clearAllMocks()
  document.body.innerHTML = ''
})

describe('fleetCloudActions send', () => {
  it('labels the box and the buttons with the session title', () => {
    const wrapper = mountTracked()
    expect(wrapper.get('[data-testid="send-box-1"]').attributes('aria-label')).toBe('Message to Session 1')
    expect(wrapper.get('[data-testid="send-1"]').attributes('aria-label')).toBe('Send message to Session 1')
    expect(wrapper.get('[data-testid="remove-1"]').attributes('aria-label')).toBe('Remove from Kontor: Session 1')
  })

  it('posts the text and clears the box', async () => {
    state.sendMessage.mockResolvedValue(makeSession('1'))
    const wrapper = mountTracked()
    const box = wrapper.get<HTMLTextAreaElement>('[data-testid="send-box-1"]')
    await box.setValue('hello')
    await wrapper.get('[data-testid="send-1"]').trigger('click')
    await flushPromises()
    expect(state.sendMessage).toHaveBeenCalledWith('1', 'hello')
    expect(box.element.value).toBe('')
  })

  it('keeps the text, shows the error and clears it on the next edit', async () => {
    state.sendMessage.mockRejectedValue(new Error('claude exited 1'))
    const wrapper = mountTracked()
    const box = wrapper.get<HTMLTextAreaElement>('[data-testid="send-box-1"]')
    await box.setValue('hello')
    await wrapper.get('[data-testid="send-1"]').trigger('click')
    await flushPromises()
    expect(box.element.value).toBe('hello')
    expect(wrapper.text()).toContain('claude exited 1')
    await box.setValue('hello again')
    expect(wrapper.text()).not.toContain('claude exited 1')
  })

  it('disables the box while sending and announces it in a live region that exists beforehand', async () => {
    let resolve!: (v: CloudSessionView) => void
    state.sendMessage.mockReturnValue(new Promise<CloudSessionView>(r => (resolve = r)))
    const wrapper = mountTracked()
    expect(wrapper.get('[data-testid="send-status-1"]').attributes('role')).toBe('status')
    await wrapper.get('[data-testid="send-box-1"]').setValue('hello')
    await wrapper.get('[data-testid="send-1"]').trigger('click')
    expect(wrapper.get('[data-testid="send-box-1"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="send-1"]').text()).toBe('Sending…')
    expect(wrapper.get('[data-testid="send-status-1"]').text()).toBe('Sending…')
    resolve(makeSession('1'))
    await flushPromises()
    expect(wrapper.get('[data-testid="send-box-1"]').attributes('disabled')).toBeUndefined()
  })

  it('does not carry a draft over to another session', async () => {
    const wrapper = mountTracked()
    await wrapper.get('[data-testid="send-box-1"]').setValue('hello')
    await wrapper.setProps({ row: cloudRows([makeSession('2')], [], [])[0]! })
    expect(wrapper.get<HTMLTextAreaElement>('[data-testid="send-box-2"]').element.value).toBe('')
  })

  it('shows the last message clamped with its full text in the title, and the last error as an alert', () => {
    const long = 'x'.repeat(400)
    const wrapper = mountTracked({ lastMessage: long, lastError: 'boom' })
    const message = wrapper.get('[data-testid="last-message-1"]')
    expect(message.classes()).toContain('line-clamp-3')
    expect(message.attributes('title')).toBe(long)
    expect(wrapper.get('[data-testid="last-error-1"]').attributes('role')).toBe('alert')
  })
})

describe('fleetCloudActions remove', () => {
  it('asks for confirmation with the exact text before removing', async () => {
    state.removeSession.mockResolvedValue(undefined)
    const wrapper = mountTracked()
    await wrapper.get('[data-testid="remove-1"]').trigger('click')
    expect(wrapper.text()).toContain('Removes the session from Kontor only. It stays on claude.ai.')
    expect(state.removeSession).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="remove-confirm-1"]').trigger('click')
    expect(state.removeSession).toHaveBeenCalledWith('1')
  })

  it('moves focus to Confirm and labels both buttons', async () => {
    const wrapper = mountTracked()
    await wrapper.get('[data-testid="remove-1"]').trigger('click')
    await nextTick()
    const confirm = wrapper.get('[data-testid="remove-confirm-1"]')
    expect(document.activeElement).toBe(confirm.element)
    expect(confirm.attributes('aria-label')).toBe('Confirm removing Session 1')
    expect(wrapper.get('[data-testid="remove-cancel-1"]').attributes('aria-label')).toBe('Cancel removing Session 1')
  })

  it('cancels the confirmation', async () => {
    const wrapper = mountTracked()
    await wrapper.get('[data-testid="remove-1"]').trigger('click')
    await wrapper.get('[data-testid="remove-cancel-1"]').trigger('click')
    expect(wrapper.text()).not.toContain('Removes the session from Kontor only.')
    expect(state.removeSession).not.toHaveBeenCalled()
  })

  it('shows a failed remove next to the remove control', async () => {
    state.removeSession.mockRejectedValue(new Error('delete failed'))
    const wrapper = mountTracked()
    await wrapper.get('[data-testid="remove-1"]').trigger('click')
    await wrapper.get('[data-testid="remove-confirm-1"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="remove-error-1"]').text()).toBe('delete failed')
  })
})

describe('fleetCloudActions track', () => {
  const remote = {
    id: 'session_cloud001',
    url: 'https://claude.ai/code/session_cloud001',
    title: 'Remote one',
    status: 'idle',
    environmentKind: 'anthropic_cloud',
    connectionStatus: '',
    lifecycleStatus: 'active',
    workerStatus: '',
    origin: '',
    repository: '',
    branch: '',
    model: '',
    lastEventAt: '',
    updatedAt: '',
    createdAt: '',
    unread: false,
    pinned: false,
  }
  const account = { configDir: '/home/a/.claude', spawners: [{ id: 'sp1', name: 'Claude Code' }], auth: null, ready: true, loginHint: '' }
  const untracked = () => cloudRows([], [account], [{ configDir: account.configDir, more: false, sessions: [remote] }])[0]!

  it('tracks a listed session through the import route under the account\'s first spawner', async () => {
    state.importSession.mockResolvedValue(makeSession('9'))
    const wrapper = mount(FleetCloudActions, { props: { row: untracked() } })
    await wrapper.get('[data-testid="track-session_cloud001"]').trigger('click')
    expect(state.importSession).toHaveBeenCalledWith({ spawnerId: 'sp1', url: remote.url, title: 'Remote one' })
  })

  it('shows a failed track as an alert', async () => {
    state.importSession.mockRejectedValue(new Error('already imported'))
    const wrapper = mount(FleetCloudActions, { props: { row: untracked() } })
    await wrapper.get('[data-testid="track-session_cloud001"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('already imported')
  })

  it('offers tracking for a Remote Control session too, under the account\'s spawner', async () => {
    state.importSession.mockResolvedValue(makeSession('9'))
    const row = cloudRows([], [account], [{ configDir: account.configDir, more: false, sessions: [{ ...remote, environmentKind: 'bridge' }] }])[0]!
    const wrapper = mount(FleetCloudActions, { props: { row } })
    await wrapper.get('[data-testid="track-session_cloud001"]').trigger('click')
    expect(state.importSession).toHaveBeenCalledWith({ spawnerId: 'sp1', url: remote.url, title: 'Remote one' })
  })

  it('says why Track is disabled when the account has no spawner', () => {
    const bare = { ...account, spawners: [] }
    const row = cloudRows([], [bare], [{ configDir: bare.configDir, more: false, sessions: [remote] }])[0]!
    const wrapper = mount(FleetCloudActions, { props: { row } })
    const button = wrapper.get('[data-testid="track-session_cloud001"]')
    expect(button.attributes('disabled')).toBeDefined()
    expect(wrapper.get(`#${button.attributes('aria-describedby')}`).text()).toContain('No Claude spawner')
  })

  it('announces a successful remove so the view can move focus', async () => {
    state.removeSession.mockResolvedValue(undefined)
    const wrapper = mountTracked()
    await wrapper.get('[data-testid="remove-1"]').trigger('click')
    await wrapper.get('[data-testid="remove-confirm-1"]').trigger('click')
    await flushPromises()
    expect(wrapper.emitted('removed')).toHaveLength(1)
  })
})
