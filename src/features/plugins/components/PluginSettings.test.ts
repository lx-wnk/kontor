import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import PluginSettings from '@/features/plugins/components/PluginSettings.vue'
import { resetSlotCaches } from '@/features/plugins/composables/usePluginSlots'

function makePlugin(id: string, capabilities: string[], state: 'active' | 'inactive' = 'active') {
  return { id, name: id, version: '1.0.0', state, updateAvailable: false, capabilities, hasSettings: false }
}

function stubFetch(pluginList: object[]) {
  vi.stubGlobal('fetch', vi.fn().mockImplementation((url: string) => {
    if (url === '/api/plugins/discover')
      return Promise.resolve({ ok: true, json: async () => [...pluginList] })
    if (String(url).includes('/deactivate') || String(url).includes('/activate'))
      return Promise.resolve({ ok: true, json: async () => ({}) })
    return Promise.resolve({ ok: true, json: async () => [] })
  }))
}

beforeEach(() => resetSlotCaches())
afterEach(() => vi.unstubAllGlobals())

it('shows a reload notice when a ui_extension plugin is deactivated', async () => {
  stubFetch([makePlugin('p1', ['ui_extension'])])
  const wrapper = mount(PluginSettings)
  await flushPromises()

  await wrapper.find('button[role="switch"]').trigger('click')
  await flushPromises()

  expect(wrapper.text().toLowerCase()).toContain('reload')
  expect(wrapper.find('[data-action="reload-now"]').exists()).toBe(true)

  const reload = vi.fn()
  vi.stubGlobal('location', { reload } as any)
  await wrapper.find('[data-action="reload-now"]').trigger('click')
  expect(reload).toHaveBeenCalledOnce()
})

it('clears the reload notice when a ui_extension plugin is re-activated', async () => {
  stubFetch([makePlugin('p1', ['ui_extension'])])
  const wrapper = mount(PluginSettings)
  await flushPromises()

  // deactivate → notice appears
  await wrapper.find('button[role="switch"]').trigger('click')
  await flushPromises()
  expect(wrapper.find('[data-action="reload-now"]').exists()).toBe(true)

  // re-activate → notice clears
  await wrapper.find('button[role="switch"]').trigger('click')
  await flushPromises()
  expect(wrapper.find('[data-action="reload-now"]').exists()).toBe(false)
})

it('does not show the reload notice for a non-ui_extension plugin', async () => {
  stubFetch([makePlugin('p1', ['route_extension'])])
  const wrapper = mount(PluginSettings)
  await flushPromises()

  await wrapper.find('button[role="switch"]').trigger('click')
  await flushPromises()

  expect(wrapper.find('[data-action="reload-now"]').exists()).toBe(false)
})

it('lists a plugin that was added while the page is open', async () => {
  const list = [makePlugin('p1', ['route_extension'])]
  stubFetch(list)
  const wrapper = mount(PluginSettings)
  await flushPromises()
  const look = wrapper.find('[data-action="look-for-plugins"]')

  await look.trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('No new plugins found')

  list.push(makePlugin('fresh', ['route_extension'], 'inactive'))
  await look.trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain('Found fresh')
  expect(wrapper.find('[aria-label="Enable plugin fresh"]').attributes('aria-checked')).toBe('false')
})

it('says so when looking for plugins fails', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 500, json: async () => ({}) }))
  const wrapper = mount(PluginSettings)
  await flushPromises()
  expect(wrapper.find('[role="alert"]').text()).toContain('HTTP 500')
  expect(wrapper.text()).not.toContain('No plugins loaded')
})

it('lists the plugins for a user without the admin role, who cannot look for new ones', async () => {
  vi.stubGlobal('fetch', vi.fn().mockImplementation(async (url: string) => {
    if (url === '/api/me')
      return { ok: true, json: async () => ({ user: { id: 'u', login: 'u' }, isAdmin: false, authEnabled: true }) }
    if (url === '/api/plugins/discover')
      return { ok: false, status: 403, json: async () => ({}) }
    return { ok: true, json: async () => url === '/api/plugins' ? [makePlugin('p1', [])] : [] }
  }))
  const { useUser } = await import('@/composables/useUser')
  await useUser().loadUser()
  const wrapper = mount(PluginSettings)
  await flushPromises()

  expect(wrapper.text()).toContain('p1')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  expect(wrapper.find('[data-action="look-for-plugins"]').exists()).toBe(false)
})
