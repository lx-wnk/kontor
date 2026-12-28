import { describe, expect, it } from 'vitest'
import { ACTIVE_VIEWS } from '../composables/useViewState'
import { NAV_GROUPS, NAV_ITEMS, navItemTestId, viewForDigit, viewTitle } from './navConfig'

describe('navConfig', () => {
  // Derived from ACTIVE_VIEWS, not from a list typed out here. The earlier
  // version compared against a literal, so it never saw ACTIVE_VIEWS at all:
  // the mission view was added there, got no entry here, and shipped green —
  // unreachable from the sidebar, and titled "Dashboard" by viewTitle's
  // fallback. A test that states an invariant must read both of its sides.
  it('has one item per ActiveView', () => {
    expect([...NAV_ITEMS.map(i => i.view)].sort()).toEqual([...ACTIVE_VIEWS].sort())
  })

  it('gives every view a title of its own', () => {
    for (const view of ACTIVE_VIEWS)
      expect(viewTitle(view)).not.toBe('')
  })

  it('groups the views as Monitor, Build and Insights, with History in the footer', () => {
    expect(NAV_GROUPS).toEqual(['Monitor', 'Build', 'Insights'])
    const viewsOf = (group: string) => NAV_ITEMS.filter(i => i.group === group).map(i => i.view)
    expect(viewsOf('Monitor')).toEqual(['zentrale', 'fleet', 'knowhow', 'github'])
    expect(viewsOf('Build')).toEqual(['pipeline', 'schedules'])
    expect(viewsOf('Insights')).toEqual(['insights'])
    expect(viewsOf('Footer')).toEqual(['history'])
  })

  it('counts the views from 1 in sidebar order, pages included and the footer left out, with 9 as the last one', () => {
    const pages = [{ id: 'a' }, { id: 'b' }, { id: 'c' }]
    expect(viewForDigit(1, pages)).toBe('zentrale')
    expect(viewForDigit(7, pages)).toBe('insights')
    expect(viewForDigit(8, pages)).toBe('page:a')
    expect(viewForDigit(9, pages)).toBe('page:c')
    expect(viewForDigit(8, [{ id: 'a' }])).toBe('page:a')
    expect(viewForDigit(9, [{ id: 'a' }])).toBe('page:a')
    expect(viewForDigit(8, [])).toBeUndefined()
  })

  it('names its icons instead of drawing them with emoji', () => {
    for (const item of NAV_ITEMS)
      expect(item.icon).toMatch(/^[a-z][a-z-]*$/)
  })

  it('titles the views like the design', () => {
    expect(viewTitle('zentrale')).toBe('Zentrale')
    expect(viewTitle('fleet')).toBe('Fleet')
    expect(viewTitle('knowhow')).toBe('Know-how')
    expect(viewTitle('github')).toBe('GitHub')
    expect(viewTitle('history')).toBe('History')
  })

  it('viewTitle returns a page\'s own title, and no core title for an unknown page', () => {
    const pages = [{ id: 'zentrale', title: 'Zentrale' }, { id: 'p-a', title: 'Morning' }]
    expect(viewTitle('page:p-a', pages)).toBe('Morning')
    expect(viewTitle('page:p-gone', pages)).toBe('')
  })

  // The stored page keeps its id and title; only its name in the UI changes.
  it('calls the page stored under the zentrale id the Ops board', () => {
    expect(viewTitle('page:zentrale', [{ id: 'zentrale', title: 'Zentrale' }])).toBe('Ops board')
    expect(navItemTestId('page:zentrale')).toBe('nav-page-zentrale')
    expect(navItemTestId('fleet')).toBe('nav-item-fleet')
  })
})
