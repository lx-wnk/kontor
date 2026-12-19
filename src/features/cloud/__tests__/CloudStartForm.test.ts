import type { CloudSessionView } from '../composables/useCloudSessions'
import type { Project, ProjectFolder, Spawner } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { shallowRef } from 'vue'
import { selectByLabel, selectOptionsById } from '@/utils/testSelect'
import CloudStartForm from '../CloudStartForm.vue'
import { StartUnconfirmedError } from '../composables/useCloudSessions'

const state = vi.hoisted(() => ({ startSession: vi.fn(), fetchProjectFolders: vi.fn(), refetchProjects: vi.fn() }))
const projects = shallowRef<Project[]>([])

vi.mock('../composables/useCloudSessions', async importOriginal => ({
  StartUnconfirmedError: (await importOriginal<typeof import('../composables/useCloudSessions')>()).StartUnconfirmedError,
  startSession: state.startSession,
}))
vi.mock('@/composables/useProjects', () => ({ useProjects: () => ({ projects, refetch: state.refetchProjects }) }))
vi.mock('@/composables/useProjectFolders', () => ({ fetchProjectFolders: state.fetchProjectFolders }))

const spawner = (id: string): Spawner => ({ id, name: `Spawner ${id}`, slug: id, command: 'claude', args: [], env: {}, adapterType: 'claude', adapterConfig: {}, builtIn: false, isDefault: false, createdAt: '', updatedAt: '' })
const folder = (id: string, overrides: Partial<ProjectFolder> = {}): ProjectFolder => ({ id, projectId: 'p1', path: `/work/${id}`, isDefault: false, createdAt: '', ...overrides })
const session = { id: '9', sessionId: 'session_9', url: '', spawnerId: 'sp1', title: 't', origin: 'started', lastMessage: '', lastMessageAt: null, lastError: '', createdAt: '', updatedAt: '' } as CloudSessionView

function mountForm(spawners = [spawner('sp1')]) {
  return mount(CloudStartForm, { props: { spawners } })
}

async function fill(wrapper: ReturnType<typeof mountForm>, description = 'Fix the flaky test') {
  await selectByLabel(wrapper.get('[data-testid="start-project"]').element, 'Project One')
  await wrapper.get('[data-testid="start-description"]').setValue(description)
}

beforeEach(() => {
  vi.clearAllMocks()
  projects.value = [{ id: 'p1', slug: 'p1', name: 'Project One', createdAt: '', updatedAt: '' } as Project]
  state.fetchProjectFolders.mockResolvedValue([folder('f1', { label: 'Docs' }), folder('f2', { isDefault: true })])
})

describe('cloudStartForm', () => {
  it('loads the folders of the chosen project and preselects the default', async () => {
    const wrapper = mountForm()
    await selectByLabel(wrapper.get('[data-testid="start-project"]').element, 'Project One')
    expect(selectOptionsById(wrapper, 'cloud-start-folder').map(o => o.label)).toEqual(['Docs', '/work/f2'])
    expect(wrapper.get('[data-testid="start-folder"]').text()).toContain('/work/f2')
  })

  it('starts with exactly spawner, folder and the trimmed description', async () => {
    state.startSession.mockResolvedValue(session)
    const wrapper = mountForm()
    await fill(wrapper, '  Fix the flaky test \n')
    await wrapper.get('[data-testid="start-form"]').trigger('submit')
    await flushPromises()
    expect(state.startSession).toHaveBeenCalledWith({ spawnerId: 'sp1', folderId: 'f2', description: 'Fix the flaky test' })
    expect(wrapper.get<HTMLTextAreaElement>('[data-testid="start-description"]').element.value).toBe('')
  })

  it('keeps Start disabled until a project and a description exist', async () => {
    const wrapper = mountForm()
    const submit = wrapper.get('[data-testid="start-submit"]')
    await wrapper.get('[data-testid="start-description"]').setValue('Do it')
    expect(submit.attributes('disabled')).toBeDefined()
    await selectByLabel(wrapper.get('[data-testid="start-project"]').element, 'Project One')
    expect(submit.attributes('disabled')).toBeUndefined()
    await wrapper.get('[data-testid="start-description"]').setValue('   ')
    expect(submit.attributes('disabled')).toBeDefined()
  })

  it('shows the server error and keeps the description', async () => {
    state.startSession.mockRejectedValue(new Error('folder is not trusted'))
    const wrapper = mountForm()
    await fill(wrapper)
    await wrapper.get('[data-testid="start-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="start-error"]').text()).toBe('folder is not trusted')
    expect(wrapper.get<HTMLTextAreaElement>('[data-testid="start-description"]').element.value).toBe('Fix the flaky test')
  })

  it('warns about an unconfirmed start, links only a claude.ai url and points to Import by link', async () => {
    const url = 'https://claude.ai/code/session_abc'
    state.startSession.mockRejectedValue(new StartUnconfirmedError('may have started', url))
    const wrapper = mountForm()
    await fill(wrapper)
    await wrapper.get('[data-testid="start-form"]').trigger('submit')
    await flushPromises()
    const warning = wrapper.get('[data-testid="start-unconfirmed"]')
    expect(warning.attributes('role')).toBe('alert')
    expect(warning.text()).toContain('Import it by link if it is not listed.')
    expect(warning.get('a').attributes('href')).toBe(url)

    state.startSession.mockRejectedValue(new StartUnconfirmedError('may have started', 'javascript:alert(1)'))
    await wrapper.get('[data-testid="start-form"]').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[data-testid="start-unconfirmed"]').find('a').exists()).toBe(false)
  })

  it('uses a secondary button so the page keeps one primary action', () => {
    expect(mountForm().get('[data-testid="start-submit"]').classes().join(' ')).not.toContain('primary')
  })
})
