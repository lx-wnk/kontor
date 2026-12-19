import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { NAV_ITEMS } from '../../utils/navConfig'
import AppIcon from './AppIcon.vue'
import { ICONS } from './icons'

describe('appIcon', () => {
  it('draws the named icon as a decorative k-icon svg', () => {
    const w = mount(AppIcon, { props: { name: 'fleet' } })
    const svg = w.get('svg')
    expect(svg.classes()).toContain('k-icon')
    expect(svg.attributes('aria-hidden')).toBe('true')
    expect(svg.findAll('rect')).toHaveLength(4)
  })

  it('renders an empty svg for an unknown name instead of throwing', () => {
    const w = mount(AppIcon, { props: { name: 'nope' } })
    expect(w.get('svg').element.children).toHaveLength(0)
  })

  it('has a drawing for every nav item icon and the shell icons', () => {
    for (const name of [...NAV_ITEMS.map(i => i.icon), 'layout', 'plus', 'gear', 'sun', 'moon', 'download', 'search', 'sparkle', 'panel', 'x'])
      expect(ICONS, name).toHaveProperty(name)
  })
})
