import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from '../composables/useToast'
import { MAX_DESCRIPTION_CHARS, MAX_PROJECT_NAME_CHARS } from '../utils/validation'
import QuickCreateProjectPanel from './QuickCreateProjectPanel.vue'

const sampleProject = {
  id: 'prj_new',
  slug: 'new-thing',
  name: 'New Thing',
  defaultSpawnerId: 'spwn_a',
  createdAt: '',
  updatedAt: '',
}
const sampleFolder = {
  id: 'fld_new',
  projectId: 'prj_new',
  path: '/home/u/new-thing',
  isDefault: true,
  createdAt: '',
}

// Asks the server whether there is a folder dialog; the calls here are counted.
vi.mock('./ChooseFolders.vue', () => ({ default: { template: '<div />' } }))

describe('quickCreateProjectPanel', () => {
  let fetchMock: ReturnType<typeof vi.fn>

  beforeEach(() => {
    fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('submits project then folder and emits created', async () => {
    fetchMock
      .mockResolvedValueOnce({ ok: true, status: 201, json: async () => sampleProject })
      .mockResolvedValueOnce({ ok: true, status: 201, json: async () => sampleFolder })

    const wrapper = mount(QuickCreateProjectPanel, {
      props: { spawners: [] },
    })
    await wrapper.find('input[name="name"]').setValue('New Thing')
    await wrapper.find('input[name="path"]').setValue('/home/u/new-thing')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock).toHaveBeenNthCalledWith(1, '/api/projects', expect.objectContaining({ method: 'POST' }))
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      '/api/projects/prj_new/folders',
      expect.objectContaining({ method: 'POST' }),
    )
    const emitted = wrapper.emitted('created')
    expect(emitted).toBeTruthy()
    expect(emitted![0][0]).toMatchObject({ id: 'prj_new' })
  })

  it('derives the slug from the name until the slug is edited by hand', async () => {
    const wrapper = mount(QuickCreateProjectPanel, { props: { spawners: [] } })
    await wrapper.find('input[name="name"]').setValue('New Thing')
    expect((wrapper.find('input[name="slug"]').element as HTMLInputElement).value).toBe('new-thing')

    await wrapper.find('input[name="slug"]').setValue('my-own-slug')
    await wrapper.find('input[name="name"]').setValue('Renamed Thing')

    expect((wrapper.find('input[name="slug"]').element as HTMLInputElement).value).toBe('my-own-slug')
  })

  it('tells the user the slug is derived and what it has to look like', () => {
    const wrapper = mount(QuickCreateProjectPanel, { props: { spawners: [] } })

    const hint = wrapper.get('[data-testid="qcp-slug-hint"]')
    expect(wrapper.find('input[name="slug"]').attributes('aria-describedby')).toBe(hint.attributes('id'))
    expect(hint.text()).toContain('Filled in from the name')
    expect(hint.text()).toContain('64 characters')
  })

  // A name written entirely in a non-Latin script derives nothing, so the slug
  // stays empty — the state that used to POST "slug":"" and come back with the
  // server's raw pattern.
  it('refuses to submit a name that derives no slug', async () => {
    const errorSpy = vi.spyOn(toast, 'error')
    const wrapper = mount(QuickCreateProjectPanel, { props: { spawners: [] } })
    await wrapper.find('input[name="name"]').setValue('プロジェクト')
    await wrapper.find('input[name="path"]').setValue('/home/u/new-thing')

    expect((wrapper.find('input[name="slug"]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.get('button[type="submit"]').attributes('disabled')).toBeDefined()

    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(fetchMock).not.toHaveBeenCalled()
    expect(errorSpy).toHaveBeenCalledWith(expect.stringContaining('Slug'))
  })

  it('never substitutes a derived slug for the one on screen', async () => {
    const errorSpy = vi.spyOn(toast, 'error')
    const wrapper = mount(QuickCreateProjectPanel, { props: { spawners: [] } })
    await wrapper.find('input[name="name"]').setValue('New Thing')
    await wrapper.find('input[name="path"]').setValue('/home/u/new-thing')
    await wrapper.find('input[name="slug"]').setValue('  ')

    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(fetchMock).not.toHaveBeenCalled()
    expect(errorSpy).toHaveBeenCalledWith(expect.stringContaining('Slug'))
  })

  it('refills the slug the moment the field is cleared, without touching the name', async () => {
    const wrapper = mount(QuickCreateProjectPanel, { props: { spawners: [] } })
    await wrapper.find('input[name="name"]').setValue('New Thing')
    await wrapper.find('input[name="slug"]').setValue('my-own-slug')

    await wrapper.find('input[name="slug"]').setValue('')

    expect((wrapper.find('input[name="slug"]').element as HTMLInputElement).value).toBe('new-thing')
  })

  it('rolls back project create when folder create fails', async () => {
    const errorSpy = vi.spyOn(toast, 'error')
    fetchMock
      .mockResolvedValueOnce({ ok: true, status: 201, json: async () => sampleProject })
      .mockResolvedValueOnce({ ok: false, status: 500, json: async () => ({ error: 'disk full' }) })
      .mockResolvedValueOnce({ ok: true, status: 204, json: async () => ({}) })

    const wrapper = mount(QuickCreateProjectPanel, {
      props: { spawners: [] },
    })
    await wrapper.find('input[name="name"]').setValue('New Thing')
    await wrapper.find('input[name="path"]').setValue('/home/u/new-thing')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(fetchMock).toHaveBeenNthCalledWith(
      3,
      '/api/projects/prj_new',
      expect.objectContaining({ method: 'DELETE' }),
    )
    expect(wrapper.emitted('created')).toBeFalsy()
    expect(errorSpy).toHaveBeenCalledWith(expect.stringContaining('disk full'))
  })

  it('surfaces slug conflict without firing folder request', async () => {
    const errorSpy = vi.spyOn(toast, 'error')
    fetchMock.mockResolvedValueOnce({
      ok: false,
      status: 409,
      json: async () => ({ error: 'slug already exists' }),
    })

    const wrapper = mount(QuickCreateProjectPanel, {
      props: { spawners: [] },
    })
    await wrapper.find('input[name="name"]').setValue('New Thing')
    await wrapper.find('input[name="path"]').setValue('/home/u/new-thing')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(errorSpy).toHaveBeenCalledWith(expect.stringContaining('slug already exists'))
  })
})

describe('quickCreateProjectPanel length limits', () => {
  it('caps the name and description fields at the limits the server enforces', () => {
    const wrapper = mount(QuickCreateProjectPanel, { props: { spawners: [] } })

    expect((wrapper.find('input[name="name"]').element as HTMLInputElement).maxLength).toBe(MAX_PROJECT_NAME_CHARS)
    expect((wrapper.find('input[name="description"]').element as HTMLInputElement).maxLength).toBe(MAX_DESCRIPTION_CHARS)
  })
})
