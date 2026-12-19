import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope } from 'vue'
import { useOnboarding } from '@/composables/useOnboarding'
import { useTheme } from '@/composables/useTheme'
import ApiKeySettings from '@/features/settings/components/ApiKeySettings.vue'
import { SECTIONS } from '@/features/settings/sections'

// The dialog is data-driven by SECTIONS (five sections, each with groups). These specs
// guard that every section keeps its groups, that old section ids still land on the
// right group, and that each group renders the panel it names.

// useTheme's watchers belong to its first caller; give them a scope that outlives a test's auto-unmount.
effectScope(true).run(() => useTheme())

function mountSettings(props: { open?: boolean, section?: string } = {}) {
  return mount(ApiKeySettings, {
    props: { open: true, ...props },
    global: {
      stubs: {
        transition: false,
        AppModal: { template: '<div><slot /></div>' },
      },
    },
  })
}

async function ready(wrapper: ReturnType<typeof mountSettings>, marker: string) {
  await vi.waitUntil(() => wrapper.find(marker).exists(), { timeout: 10000, interval: 10 })
  await flushPromises()
}

const navButtons = (w: ReturnType<typeof mountSettings>) => w.findAll('nav[aria-label="Settings sections"] > button')

describe('apiKeySettings dialog', () => {
  beforeEach(() => {
    // Every panel in a section mounts together; an empty list suits most of them.
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, status: 200, json: async () => [] })))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renders one nav item per section, General first', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '#s-appearance')
    expect(navButtons(wrapper).map(b => b.text())).toEqual(SECTIONS.map(s => s.label))
    expect(navButtons(wrapper)[0].attributes('aria-current')).toBe('page')
  })

  it('marks the clicked section current and lists its groups', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '#s-appearance')
    const access = wrapper.get('[data-testid="settings-nav-access"]')
    await access.trigger('click')
    await ready(wrapper, '#s-grants')
    expect(access.attributes('aria-current')).toBe('page')
    const groups = SECTIONS.find(s => s.id === 'access')!.groups.filter(g => g !== 'Remotes')
    const ids = wrapper.findAll('.set-pane .set-grp').map(g => g.attributes('id'))
    // Remotes is auth-gated: absent from the body, the sub-nav and the chips while auth is off.
    expect(wrapper.find('[aria-label="Access groups"]').text()).not.toContain('Remotes')
    expect(ids).toEqual(['s-mcp-keys', 's-grants', 's-saved-permissions'])
    expect(wrapper.findAll('.set-jump .k-chip').map(c => c.text())).toEqual([...groups])
  })

  it.each([
    ['updates', 'general', '#s-updates'],
    ['obsidian', 'integrations', '#s-obsidian'],
    ['github', 'integrations', '#s-github'],
    ['spawners', 'agents', '#s-spawners'],
    ['permissionPresets', 'access', '#s-saved-permissions'],
    ['server', 'advanced', '#s-server'],
  ])('opens old id %s on section %s', async (old, section, marker) => {
    const wrapper = mountSettings({ section: old })
    await ready(wrapper, marker)
    expect(wrapper.get(`[data-testid="settings-nav-${section}"]`).attributes('aria-current')).toBe('page')
    expect(wrapper.find('.k-nav__item[aria-current="location"]').text()).toBe(wrapper.get(marker).get('h3').text())
  })

  // Registry and Memory are sibling panels in Integrations; a swapped or deleted one is
  // invisible without pinning which panel each group opens.
  it('renders the Registry list under Applications and Memory under Memory', async () => {
    const wrapper = mountSettings({ section: 'registry' })
    await ready(wrapper, '[data-testid="resource-kind-application"]')
    expect(wrapper.get('#s-applications').find('[data-testid="resource-kind-application"]').exists()).toBe(true)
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
    const wrapper = mountSettings({ section: old })
    await vi.waitUntil(() => wrapper.findAll(`.set-grp h3`).some(h => h.classes().includes('set-panel-title') && h.text() === title), { timeout: 10000, interval: 10 })
    const same = wrapper.findAll('.set-grp h3').filter(h => h.text() === title)
    expect(same.filter(h => !h.classes().includes('set-panel-title'))).toHaveLength(1)
  })

  it('does not offer the workflow patterns section any more', async () => {
    const wrapper = mountSettings({ section: 'analytics' })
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

  it('re-runs setup: shows the wizard and closes the dialog', async () => {
    const wrapper = mountSettings()
    await ready(wrapper, '[data-testid="settings-run-setup"]')
    await wrapper.get('[data-testid="settings-run-setup"]').trigger('click')
    expect(useOnboarding().visible.value).toBe(true)
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})
