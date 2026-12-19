import type { Spawner } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { selectOptionsById } from '@/utils/testSelect'
import FleetImportForm from '../FleetImportForm.vue'

const state = vi.hoisted(() => ({ importSession: vi.fn() }))
vi.mock('@/features/cloud', async () => ({
  importSession: state.importSession,
  useClaudeSpawnerPicker: (await import('@/features/cloud/claudeSpawners')).useClaudeSpawnerPicker,
}))

const spawner = (id: string, adapterType: Spawner['adapterType']): Spawner => ({ id, name: `Spawner ${id}`, slug: id, command: 'claude', args: [], env: {}, adapterType, adapterConfig: {}, builtIn: false, isDefault: false, createdAt: '', updatedAt: '' })
const mountForm = (spawners = [spawner('sp1', 'claude')]) => mount(FleetImportForm, { props: { spawners } })

beforeEach(() => vi.clearAllMocks())

describe('fleetImportForm', () => {
  it('offers only claude spawners, including those with an empty adapter type', () => {
    const wrapper = mountForm([spawner('a', 'claude'), spawner('b', 'ollama'), spawner('c', '' as Spawner['adapterType']), spawner('d', 'custom')])
    expect(selectOptionsById(wrapper, 'cloud-import-spawner').map(o => o.value)).toEqual(['a', 'c'])
  })

  it('posts the import and clears the fields afterwards', async () => {
    state.importSession.mockResolvedValue({})
    const wrapper = mountForm()
    await wrapper.get('[data-testid="import-url"]').setValue('https://claude.ai/code/session_x')
    await wrapper.get('[data-testid="import-title"]').setValue('My title')
    await wrapper.get('[data-testid="import-form"]').trigger('submit')
    await flushPromises()
    expect(state.importSession).toHaveBeenCalledWith({ spawnerId: 'sp1', url: 'https://claude.ai/code/session_x', title: 'My title' })
    expect(wrapper.get<HTMLInputElement>('[data-testid="import-url"]').element.value).toBe('')
    expect(wrapper.get<HTMLInputElement>('[data-testid="import-title"]').element.value).toBe('')
  })

  it('shows Importing… while in flight and disables a second submit', async () => {
    state.importSession.mockReturnValue(new Promise(() => {}))
    const wrapper = mountForm()
    await wrapper.get('[data-testid="import-url"]').setValue('https://claude.ai/code/session_x')
    await wrapper.get('[data-testid="import-form"]').trigger('submit')
    await wrapper.get('[data-testid="import-form"]').trigger('submit')
    expect(wrapper.get('[data-testid="import-submit"]').text()).toBe('Importing…')
    expect(state.importSession).toHaveBeenCalledOnce()
  })

  it('shows the server error as an alert and keeps the url', async () => {
    state.importSession.mockRejectedValue(new Error('session not found'))
    const wrapper = mountForm()
    await wrapper.get('[data-testid="import-url"]').setValue('https://claude.ai/code/session_x')
    await wrapper.get('[data-testid="import-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('session not found')
    expect(wrapper.get<HTMLInputElement>('[data-testid="import-url"]').element.value).toBe('https://claude.ai/code/session_x')
  })

  it('keeps Import disabled without a url', () => {
    expect(mountForm().get('[data-testid="import-submit"]').attributes('disabled')).toBeDefined()
  })
})
