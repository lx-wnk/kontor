import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import AppShell from './AppShell.vue'

describe('appShell', () => {
  it('renders all four slots', () => {
    const w = mount(AppShell, {
      slots: {
        sidebar: '<div>SIDEBAR</div>',
        topbar: '<div>TOPBAR</div>',
        default: '<div>CONTENT</div>',
        statusbar: '<div>STATUS</div>',
      },
    })
    const t = w.text()
    expect(t).toContain('SIDEBAR')
    expect(t).toContain('TOPBAR')
    expect(t).toContain('CONTENT')
    expect(t).toContain('STATUS')
  })

  it('puts the dock beside the main column, not inside its scrolling pane', () => {
    const w = mount(AppShell, { slots: { dock: '<aside data-testid="dock">DOCK</aside>' } })
    const dock = w.get('[data-testid="dock"]')
    expect(w.get('#main-content').element.contains(dock.element)).toBe(false)
    expect(dock.element.parentElement?.previousElementSibling?.contains(w.get('#main-content').element)).toBe(true)
  })

  it('puts the cover over the page, which stays mounted but unseen', async () => {
    const w = mount(AppShell, { slots: { default: '<p>PAGE</p>', cover: '<p>COVER</p>' } })
    expect(w.get('#main-content').text()).toBe('PAGE')
    await w.setProps({ covered: true })
    expect(w.findAll('#main-content').map(m => m.text())).toEqual(['COVER'])
    expect(w.findAll('main')[0].text()).toBe('PAGE')
    expect(w.findAll('main')[0].classes()).toContain('invisible')
  })

  it('has a skip-to-content link targeting #main-content', () => {
    const w = mount(AppShell)
    const link = w.find('a[href="#main-content"]')
    expect(link.exists()).toBe(true)
  })

  it('main region is focusable (tabindex -1) with id main-content', () => {
    const w = mount(AppShell)
    const main = w.get('#main-content')
    expect(main.attributes('tabindex')).toBe('-1')
  })

  // Without a positioned <main>, every absolutely positioned descendant (each
  // `sr-only`, like the hidden data table under a chart) takes the viewport as
  // its containing block, escapes the pane's overflow and makes the document
  // itself scroll. tests/e2e/document-scroll.spec.ts measures the real layout.
  it('main is the containing block for its absolutely positioned content', () => {
    const w = mount(AppShell)
    expect(w.get('#main-content').classes()).toContain('relative')
  })
})
