import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { createFolder, deleteFolder, fetchProjectFolders, updateFolder } from '@/composables/useProjectFolders'
import { updateProject } from '@/composables/useProjects'
import { toast } from '@/composables/useToast'
import ProjectSettings from '@/features/settings/components/ProjectSettings.vue'
import { projectDrafts } from '@/features/settings/projectDrafts'
import { MAX_DESCRIPTION_CHARS, MAX_PROJECT_NAME_CHARS } from '@/utils/validation'

const pipeline = vi.hoisted(() => ({ save: vi.fn() }))

vi.mock('@/composables/useProjects', () => ({
  useProjects: () => ({
    projects: ref([
      { id: 'p1', slug: 'web', name: 'Web', vaultFolder: 'work/web', folders: [{ id: 'f1', path: '/code/web' }], createdAt: '', updatedAt: '' },
      { id: 'p2', slug: 'legacy-key', name: 'Renamed Later', folders: [], createdAt: '', updatedAt: '' },
    ]),
    isLoading: ref(false),
    error: ref(''),
    refetch: vi.fn(),
  }),
  createProject: vi.fn(),
  updateProject: vi.fn(),
  deleteProject: vi.fn(),
}))

vi.mock('@/composables/useSpawners', () => ({
  useSpawners: () => ({ spawners: ref([]) }),
}))

vi.mock('@/composables/projectSuggestions', () => ({
  fetchProjectSuggestions: vi.fn().mockResolvedValue([{ path: '/x' }, { path: '/y' }]),
}))

vi.mock('@/composables/useProjectFolders', () => ({
  fetchProjectFolders: vi.fn(),
  createFolder: vi.fn().mockResolvedValue({ id: 'new' }),
  updateFolder: vi.fn(),
  deleteFolder: vi.fn(),
}))

vi.mock('@/features/pipeline', () => ({
  useProjectPipelineConfig: () => ({
    config: ref({ stageModels: {}, stageSpawners: {} }),
    loading: ref(false),
    error: ref(null),
    fetch: vi.fn(),
    save: pipeline.save,
  }),
}))

vi.mock('@/components/AddProjectsDialog.vue', () => ({ default: { template: '<div data-testid="add-dialog" />' } }))
vi.mock('@/components/ChooseFolders.vue', () => ({
  default: { emits: ['chosen'], template: '<button data-testid="choose" @click="$emit(\'chosen\', [\'/a\', \'/c\'])" />' },
}))

const folder = { projectId: 'p1', label: '', createdAt: '', updatedAt: '' }

beforeEach(() => {
  vi.clearAllMocks()
  for (const id of Object.keys(projectDrafts))
    delete projectDrafts[id]
  vi.mocked(fetchProjectFolders).mockResolvedValue([
    { ...folder, id: 'f1', path: '/a', isDefault: true },
    { ...folder, id: 'f2', path: '/b', isDefault: false },
  ])
})

async function edit(slug = 'web', tab = 'general') {
  const w = mount(ProjectSettings)
  await flushPromises()
  await w.get(`[data-testid="proj-edit-${slug}"]`).trigger('click')
  await flushPromises()
  await w.get(`[data-testid="proj-tab-${tab}"]`).trigger('click')
  return w
}

type Wrapper = Awaited<ReturnType<typeof edit>>
const value = (w: Wrapper, id: string) => (w.get(`[data-testid="${id}"]`).element as HTMLInputElement).value

async function save(w: Wrapper) {
  await w.get('[data-testid="proj-save"]').trigger('click')
  await flushPromises()
}

describe('project list', () => {
  it('shows each project with its folders and points at the folders without one', async () => {
    const w = mount(ProjectSettings)
    await flushPromises()
    expect(w.get('[data-testid="proj-edit-web"]').text()).toContain('/code/web')
    expect(w.get('[data-testid="proj-unassigned"]').text()).toContain('2 folders')
    await w.get('[data-testid="proj-unassigned"] button').trigger('click')
    expect(w.find('[data-testid="add-dialog"]').exists()).toBe(true)
  })
})

describe('project editor', () => {
  it('never re-keys a project when its name is edited, and says what the slug is', async () => {
    const w = await edit('legacy-key')
    await w.get('[data-testid="proj-name"]').setValue('Another name')
    expect(value(w, 'proj-slug')).toBe('legacy-key')
    const hint = w.get('[data-testid="proj-slug-hint"]')
    expect(w.get('[data-testid="proj-slug"]').attributes('aria-describedby')).toBe(hint.attributes('id'))
    expect(hint.text()).toContain('lookup key')
    expect(hint.text()).toContain('64 characters')
  })

  it('caps the name and description fields at the limits the server enforces', async () => {
    const w = await edit()
    expect((w.get('[data-testid="proj-name"]').element as HTMLInputElement).maxLength).toBe(MAX_PROJECT_NAME_CHARS)
    expect((w.get('#proj-desc').element as HTMLInputElement).maxLength).toBe(MAX_DESCRIPTION_CHARS)
  })

  it('sends only what changed, trimmed, says so, and clears an emptied field', async () => {
    const said = vi.spyOn(toast, 'success')
    const w = await edit()
    expect(w.find('[data-testid="proj-save"]').exists()).toBe(false)
    await w.get('[data-testid="proj-vault-folder"]').setValue('  work/web-shop ')
    await save(w)
    expect(vi.mocked(updateProject).mock.lastCall).toEqual(['p1', { vaultFolder: 'work/web-shop' }])
    expect(said).toHaveBeenCalledWith('Project Web saved.')
    expect(w.find('[data-testid="proj-save"]').exists()).toBe(false)
    expect(updateFolder).not.toHaveBeenCalled()
    expect(pipeline.save).not.toHaveBeenCalled()

    await w.get('[data-testid="proj-vault-folder"]').setValue('')
    await save(w)
    expect(vi.mocked(updateProject).mock.lastCall).toEqual(['p1', { vaultFolder: null }])
  })

  it('sets what Kontor writes into the tickets, and turns it off again', async () => {
    const w = await edit()
    const select = w.findAllComponents({ name: 'AppSelect' }).find(s => s.props('id') === 'proj-tickets')!
    expect(select.props('modelValue')).toBe('')
    for (const [picked, sent] of [['full', 'full'], ['', null]] as const) {
      select.vm.$emit('update:modelValue', picked)
      await flushPromises()
      await save(w)
      expect(vi.mocked(updateProject).mock.lastCall).toEqual(['p1', { ticketUpdates: sent }])
    }
  })

  it('chooses how approved pull requests are merged, never by default', async () => {
    const w = await edit()
    const select = w.findAllComponents({ name: 'AppSelect' }).find(s => s.props('id') === 'proj-pr-merge')!
    expect(select.props('modelValue')).toBe('')
    for (const [picked, sent] of [['squash', 'squash'], ['', null]] as const) {
      select.vm.$emit('update:modelValue', picked)
      await flushPromises()
      await save(w)
      expect(vi.mocked(updateProject).mock.lastCall).toEqual(['p1', { prMerge: sent }])
    }
  })

  it('lets a project override whether pull requests open on their own, and follow the setting again', async () => {
    const w = await edit()
    const select = w.findAllComponents({ name: 'AppSelect' }).find(s => s.props('id') === 'proj-allow-push')!
    expect(select.props('modelValue')).toBe('')
    for (const [picked, sent] of [['false', false], ['true', true], ['', null]] as const) {
      select.vm.$emit('update:modelValue', picked)
      await flushPromises()
      await save(w)
      expect(vi.mocked(updateProject).mock.lastCall).toEqual(['p1', { allowPush: sent }])
    }
  })

  it('adds, removes and re-defaults folders in one save; one it has already is not added twice', async () => {
    const w = await edit('web', 'folders')
    await w.get('[data-testid="choose"]').trigger('click')
    expect(w.findAll('input[type="radio"]')).toHaveLength(3)
    await w.get('button[aria-label="Remove /a"]').trigger('click')
    await save(w)
    expect(vi.mocked(deleteFolder).mock.calls).toEqual([['p1', 'f1']])
    // The removed folder was the default, so the next one takes over.
    expect(vi.mocked(updateFolder).mock.calls).toEqual([['p1', 'f2', { path: '/b', label: null, isDefault: true }]])
    expect(vi.mocked(createFolder).mock.calls).toEqual([['p1', { path: '/c', label: null, isDefault: false }]])
    expect(updateProject).not.toHaveBeenCalled()
  })

  it('keeps what failed as unsaved and does not repeat what was stored', async () => {
    const said = vi.spyOn(toast, 'error')
    vi.mocked(updateFolder).mockRejectedValueOnce(new Error('path is gone'))
    const w = await edit()
    await w.get('[data-testid="proj-name"]').setValue('Shop')
    await w.get('[data-testid="proj-tab-folders"]').trigger('click')
    await w.get('input[aria-label="Label of /b"]').setValue('api')
    await save(w)
    expect(said).toHaveBeenCalledWith('Not everything was saved: path is gone')
    await save(w)
    expect(updateProject).toHaveBeenCalledTimes(1)
    expect(updateFolder).toHaveBeenCalledTimes(2)
    expect(w.find('[data-testid="proj-save"]').exists()).toBe(false)
  })

  it('keeps unsaved changes over a visit elsewhere and marks the project', async () => {
    const first = await edit()
    await first.get('[data-testid="proj-name"]').setValue('Shop')
    first.unmount()
    const w = mount(ProjectSettings)
    await flushPromises()
    expect(w.get('[data-testid="proj-edit-web"]').text()).toContain('Unsaved changes')
    await w.get('[data-testid="proj-edit-web"]').trigger('click')
    await flushPromises()
    expect(value(w, 'proj-name')).toBe('Shop')
    await w.findAll('button').find(b => b.text() === 'Discard')!.trigger('click')
    expect(value(w, 'proj-name')).toBe('Web')
    expect(projectDrafts).toEqual({})
  })
})
