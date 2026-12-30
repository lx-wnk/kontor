import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ScheduleForm from '@/components/ScheduleForm.vue'
import { usePairing } from '@/composables/usePairing'

const { paired } = usePairing()

afterEach(() => {
  vi.unstubAllGlobals()
  paired.value = null
})

describe('scheduleForm — applications', () => {
  it('sends the project and names the projects an application is limited to', async () => {
    const posts: string[] = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST')
        posts.push(String(init.body))
      const body = {
        '/api/applications': [{ resourceId: 'res-mail', serverName: 'mail', attachAll: false, allowedSpawners: [], allowedProjects: ['p1', 'gone-1234-abcd'], requiredEnv: [], secrets: [], tools: [] }],
        '/api/spawners': [],
        '/api/projects': [{ id: 'p1', name: 'Website', slug: 'website' }],
      }[url] ?? { id: 's1' }
      return { ok: true, status: 200, json: async () => body }
    }))
    const wrapper = mount(ScheduleForm)
    await flushPromises()

    expect(wrapper.find('[data-testid="schedule-application-limit-res-mail"]').text()).toBe('Limited to: Website, Removed project (gone-123)')
    wrapper.findAllComponents({ name: 'AppSelect' }).find(c => c.props('id') === 'schedule-project')!.vm.$emit('update:modelValue', 'p1')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(JSON.parse(posts[0]).projectId).toBe('p1')
    wrapper.unmount()
  })

  it('sends the applications the user ticked', async () => {
    paired.value = true
    const calls: Array<{ url: string, init?: RequestInit }> = []
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, init })
      if (url === '/api/applications') {
        return { ok: true, status: 200, json: async () => [
          { resourceId: 'res-mail', serverName: 'mail', attachAll: false, allowedSpawners: [], allowedProjects: [], requiredEnv: [], secrets: [], tools: [] },
          { resourceId: 'res-notes', serverName: 'notes', attachAll: true, allowedSpawners: [], allowedProjects: [], requiredEnv: [], secrets: [], tools: [] },
        ] }
      }
      if (url === '/api/spawners' || url === '/api/projects')
        return { ok: true, status: 200, json: async () => [] }
      return { ok: true, status: 200, json: async () => ({ id: 's1', applications: ['res-mail'] }) }
    }))

    const wrapper = mount(ScheduleForm)
    await flushPromises()

    expect(wrapper.find('[data-testid="schedule-application-res-notes"]').attributes('disabled')).toBeDefined()
    await wrapper.find('[data-testid="schedule-application-res-mail"]').setValue(true)
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    const post = calls.find(c => c.url === '/api/schedules' && c.init?.method === 'POST')
    expect(JSON.parse(String(post?.init?.body)).applications).toEqual(['res-mail'])
    wrapper.unmount()
  })

  it('lets only a paired browser tick one, and says how to pair', async () => {
    paired.value = false
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({ ok: true, status: 200, json: async () => url === '/api/applications'
      ? [{ resourceId: 'res-mail', serverName: 'mail', attachAll: false, allowedSpawners: [], allowedProjects: [], requiredEnv: [], secrets: [], tools: [] }]
      : [] })))
    const wrapper = mount(ScheduleForm)
    await flushPromises()

    expect(wrapper.find('[data-testid="schedule-application-res-mail"]').attributes('disabled')).toBeDefined()
    expect(wrapper.find('[data-testid="pairing-hint"]').exists()).toBe(true)
    wrapper.unmount()
  })

  describe('spawner limit line', () => {
    function stubFetch(allowedSpawners: string[]) {
      vi.stubGlobal('fetch', vi.fn(async (url: string) => {
        if (url === '/api/applications') {
          return { ok: true, status: 200, json: async () => [
            { resourceId: 'res-mail', serverName: 'mail', attachAll: false, allowedSpawners, allowedProjects: [], requiredEnv: [], secrets: [], tools: [] },
          ] }
        }
        if (url === '/api/spawners') {
          return { ok: true, status: 200, json: async () => [
            { id: 'sp-1', name: 'Claude (default)' },
            { id: 'sp-2', name: 'Claude Work' },
          ] }
        }
        return { ok: true, status: 200, json: async () => [] }
      }))
    }

    it('names the spawners a restricted application is limited to, in stored order', async () => {
      stubFetch(['sp-1', 'sp-2'])
      const wrapper = mount(ScheduleForm)
      await flushPromises()

      expect(wrapper.find('[data-testid="schedule-application-limit-res-mail"]').text()).toBe('Limited to: Claude (default), Claude Work')
      wrapper.unmount()
    })

    it('labels an unknown spawner id as removed', async () => {
      stubFetch(['gone-1234-abcd'])
      const wrapper = mount(ScheduleForm)
      await flushPromises()

      expect(wrapper.find('[data-testid="schedule-application-limit-res-mail"]').text()).toBe('Limited to: Removed spawner (gone-123)')
      wrapper.unmount()
    })

    it('shows no limit line for an unrestricted application', async () => {
      stubFetch([])
      const wrapper = mount(ScheduleForm)
      await flushPromises()

      expect(wrapper.find('[data-testid="schedule-application-res-mail"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="schedule-application-limit-res-mail"]').exists()).toBe(false)
      wrapper.unmount()
    })
  })
})
