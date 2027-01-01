import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope } from 'vue'
import { useOnboarding } from '@/composables/useOnboarding'
import { useTheme } from '@/composables/useTheme'
import { SECTIONS } from '@/features/settings/sections'
import SettingsView from '@/features/settings/SettingsView.vue'

// The page is data-driven by SECTIONS (five sections, each with groups). These specs
// guard that every group is offered, that old section ids still land on the right
// group, and that each group renders the panel it names, alone.

// useTheme's watchers belong to its first caller; give them a scope that outlives a test's auto-unmount.
effectScope(true).run(() => useTheme())

function mountSettings(section?: string) {
  return mount(SettingsView, { props: { target: { section } } })
}

async function ready(wrapper: ReturnType<typeof mountSettings>, marker: string) {
  await vi.waitUntil(() => wrapper.find(marker).exists(), { timeout: 10000, interval: 10 })
  await flushPromises()
}

const navItems = (w: ReturnType<typeof mountSettings>) => w.findAll('nav .k-nav__item').map(b => b.text())
const shown = (w: ReturnType<typeof mountSettings>) => w.findAll('.set-pane .set-grp').filter(g => (g.element as HTMLElement).style.display !== 'none').map(g => g.attributes('id'))

describe('settings page', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, status: 200, json: async () => [] })))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists every group and starts with the first; Users and Remotes need logins', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '#s-appearance')
    expect(navItems(wrapper)).toEqual(SECTIONS.flatMap(s => [...s.groups]).filter(g => !['Users', 'Remotes'].includes(g)))
    expect(wrapper.get('[data-testid="settings-nav-appearance"]').attributes('aria-current')).toBe('page')
    expect(shown(wrapper)).toEqual(['s-appearance'])
  })

  it('shows only the clicked group, of the same section and of another one', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '#s-appearance')
    await wrapper.get('[data-testid="settings-nav-updates"]').trigger('click')
    expect(shown(wrapper)).toEqual(['s-updates'])
    await wrapper.get('[data-testid="settings-nav-grants"]').trigger('click')
    await ready(wrapper, '#s-grants')
    expect(shown(wrapper)).toEqual(['s-grants'])
    expect(wrapper.findAll('nav [aria-current="page"]').map(b => b.text())).toEqual(['Grants'])
  })

  it('keeps what was typed in a group while others are looked at', async () => {
    const wrapper = mountSettings('projects')
    await ready(wrapper, '[data-testid="proj-new"]')
    const opened = wrapper.get('[data-testid="proj-new"]').element
    await wrapper.get('[data-testid="settings-nav-spawners"]').trigger('click')
    await wrapper.get('[data-testid="settings-nav-grants"]').trigger('click')
    await ready(wrapper, '#s-grants')
    await wrapper.get('[data-testid="settings-nav-projects"]').trigger('click')
    await ready(wrapper, '[data-testid="proj-new"]')
    expect(wrapper.get('[data-testid="proj-new"]').element).toBe(opened)
    expect(shown(wrapper)).toEqual(['s-projects'])
  })

  it('finds a group by what it holds and opens the first hit on Enter', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '#s-appearance')
    const search = wrapper.get('[data-testid="settings-search"]')
    await search.setValue('Slack')
    expect(navItems(wrapper)).toEqual(['Notifications'])
    await search.trigger('keydown', { key: 'Enter' })
    expect(shown(wrapper)).toEqual(['s-notifications'])
    await search.setValue('no such thing')
    expect(wrapper.text()).toContain('No setting found.')
  })

  it.each([
    ['updates', '#s-updates'],
    ['agents', '#s-projects'],
    ['obsidian', '#s-obsidian'],
    ['github', '#s-github'],
    ['spawners', '#s-spawners'],
    ['permissionPresets', '#s-saved-permissions'],
    ['server', '#s-server'],
  ])('opens id %s on %s', async (id, marker) => {
    const wrapper = mountSettings(id)
    await ready(wrapper, marker)
    expect(shown(wrapper)).toEqual([marker.slice(1)])
    expect(wrapper.get('nav [aria-current="page"]').text()).toBe(wrapper.get(marker).get('h2').text())
  })

  it('opens the asked group again when it is asked for a second time', async () => {
    const wrapper = mountSettings('updates')
    await ready(wrapper, '#s-updates')
    await wrapper.get('[data-testid="settings-nav-setup"]').trigger('click')
    await wrapper.setProps({ target: { section: 'updates' } })
    expect(shown(wrapper)).toEqual(['s-updates'])
  })

  // Registry and Memory are sibling panels in Integrations; a swapped or deleted one is
  // invisible without pinning which panel each group opens.
  it('renders the Registry list under Applications and Memory under Memory', async () => {
    const wrapper = mountSettings('registry')
    await ready(wrapper, '[data-testid="resource-kind-application"]')
    expect(wrapper.get('#s-applications').find('[data-testid="resource-kind-application"]').exists()).toBe(true)
    await wrapper.get('[data-testid="settings-nav-memory"]').trigger('click')
    await ready(wrapper, '[data-testid="memory-space-new"]')
    expect(wrapper.get('#s-memory').find('[data-testid="memory-space-new"]').exists()).toBe(true)
  })

  // The panels carry their own title; the ones that repeat the group title are marked so
  // the group heading is the only one shown (settings.css hides `.set-grp .set-panel-title`).
  it.each([
    ['github', 'GitHub'],
    ['updates', 'Updates'],
    ['hooks', 'Claude Code hooks'],
    ['notifications', 'Notifications'],
  ])('shows the %s group title once', async (old, title) => {
    const wrapper = mountSettings(old)
    await vi.waitUntil(() => wrapper.findAll(`.set-grp h3`).some(h => h.classes().includes('set-panel-title') && h.text() === title), { timeout: 10000, interval: 10 })
    const same = wrapper.findAll('.set-grp h2, .set-grp h3').filter(h => h.text() === title)
    expect(same.filter(h => !h.classes().includes('set-panel-title'))).toHaveLength(1)
  })

  it('does not offer the workflow patterns section any more', async () => {
    const wrapper = mountSettings('analytics')
    await ready(wrapper, '#s-appearance')
    expect(wrapper.text()).not.toContain('Workflow Patterns')
  })

  it('switches the palette and the mode through radio cards', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '[data-testid="settings-palette-graphite"]')
    await wrapper.get('[data-testid="settings-palette-graphite"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-testid="settings-palette-graphite"]').attributes('aria-checked')).toBe('true')
    expect(document.documentElement.dataset.theme).toMatch(/^graphite-/)
    await wrapper.get('[data-testid="settings-mode-light"]').trigger('click')
    await flushPromises()
    expect(document.documentElement.dataset.theme).toBe('graphite-light')
    await wrapper.get('[data-testid="settings-palette-kontor"]').trigger('click')
    await flushPromises()
    expect(document.documentElement.dataset.theme).toBe('light')
  })

  it('chooses a palette per mode, and says which one is dark only', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '[data-testid="settings-palette-synthwave-84"]')
    const card = (id: string) => wrapper.get(`[data-testid="settings-palette-${id}"]`)
    await card('kontor').trigger('click')
    expect(card('synthwave-84').text()).toContain('Dark only')
    await card('synthwave-84').trigger('click')
    expect(card('synthwave-84').text()).toContain('Used in dark mode')
    expect(card('kontor').text()).toContain('Used in light mode')

    await card('scope-light').trigger('click')
    expect(card('synthwave-84').attributes('disabled')).toBeDefined()
    await card('nord').trigger('click')
    expect(card('nord').attributes('aria-checked')).toBe('true')
    expect(wrapper.get('[data-testid="settings-mode-light"]').text()).toContain('Nord')
    expect(wrapper.get('[data-testid="settings-mode-dark"]').text()).toContain('SynthWave')

    await card('scope-both').trigger('click')
    await card('kontor').trigger('click')
    expect(card('kontor').attributes('aria-checked')).toBe('true')
  })

  it('makes a palette from the chosen one, and deletes it again', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '[data-testid="settings-palette-dracula"]')
    await wrapper.get('[data-testid="settings-palette-dracula"]').trigger('click')
    await wrapper.get('[data-testid="settings-palette-new"]').trigger('click')
    const field = (id: string) => document.querySelector<HTMLInputElement>(`[data-testid="${id}"]`)!
    await vi.waitUntil(() => field('palette-name'), { timeout: 10000, interval: 10 })
    const type = async (id: string, value: string) => {
      field(id).value = value
      field(id).dispatchEvent(new Event('input'))
      await flushPromises()
    }
    await type('palette-name', 'Night shift')
    await type('palette-dark-bg', '#FFFFFF')
    expect(field('palette-problem').textContent).toContain('too light')
    expect(field('palette-save').disabled).toBe(true)
    await type('palette-dark-bg', '101820')
    document.querySelector('#palette-form')!.dispatchEvent(new Event('submit'))
    await flushPromises()
    const own = wrapper.findAll('[data-testid^="settings-palette-custom-"]')
    expect(own.map(c => c.get('.pal-label > span').text())).toEqual(['Night shift'])
    expect(own[0].attributes('aria-checked')).toBe('true')
    expect(JSON.parse(localStorage.getItem('agent-custom-palettes')!)[0].dark.bg).toBe('#101820')

    await wrapper.get('[data-testid^="settings-palette-edit-"]').trigger('click')
    await flushPromises()
    field('palette-delete').click()
    await flushPromises()
    field('palette-delete').click()
    await flushPromises()
    expect(wrapper.find('[data-testid^="settings-palette-custom-"]').exists()).toBe(false)
    await wrapper.get('[data-testid="settings-palette-kontor"]').trigger('click')
  })

  it('re-runs setup: shows the wizard and closes the settings', async () => {
    const wrapper = mountSettings('setup')
    await ready(wrapper, '[data-testid="settings-run-setup"]')
    await wrapper.get('[data-testid="settings-run-setup"]').trigger('click')
    expect(useOnboarding().visible.value).toBe(true)
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})
