import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import AppTopbar from './AppTopbar.vue'

const props = { title: 'Insights', dockOpen: false }

describe('appTopbar', () => {
  it('renders the title it is given as the page heading', () => {
    const w = mount(AppTopbar, { props })
    expect(w.get('h1').text()).toBe('Insights')
  })

  it('renders the cta slot', () => {
    const w = mount(AppTopbar, {
      props,
      slots: { cta: '<button>New agent</button>' },
    })
    expect(w.text()).toContain('New agent')
  })

  // Search narrows the agent roster only, so it lives in the roster toolbar; on
  // every other view the topbar field promised a filter that never ran.
  it('carries no search field', () => {
    const w = mount(AppTopbar, { props })
    expect(w.find('input').exists()).toBe(false)
  })

  it('carries no settings button — it sits with the other global actions in the sidebar', () => {
    const w = mount(AppTopbar, { props })
    expect(w.find('button[aria-label="Settings"]').exists()).toBe(false)
  })

  it('asks for the search palette', async () => {
    const w = mount(AppTopbar, { props })
    await w.get('[data-testid="topbar-search"]').trigger('click')
    expect(w.emitted('openSearch')).toHaveLength(1)
  })

  it('toggles the Kontor session dock and shows whether it is open', async () => {
    const w = mount(AppTopbar, { props })
    const dock = w.get('[data-testid="topbar-dock"]')
    expect(dock.attributes('aria-pressed')).toBe('false')
    await dock.trigger('click')
    expect(w.emitted('toggleDock')).toHaveLength(1)
    await w.setProps({ dockOpen: true })
    expect(dock.attributes('aria-pressed')).toBe('true')
  })
})
