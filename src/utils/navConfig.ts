import type { ActiveView, CoreView } from '../composables/useViewState'
import { ZENTRALE_PAGE_ID } from '@/features/workspace/layout'
import { pageIdOf } from '../composables/useViewState'

export type NavGroup = 'Monitor' | 'Build' | 'Insights'

export interface NavItemConfig {
  view: CoreView
  label: string
  // An icon name; the shell draws it.
  icon: string
  // 'Footer' items sit with Settings below the nav, outside NAV_GROUPS.
  group: NavGroup | 'Footer'
  // false keeps the view off the hub's launcher ring, which holds eight.
  hub?: false
}

// A sidebar count: gold ('signal') only for what needs the user.
export interface NavCount {
  n: number
  tone: 'signal' | 'neutral'
}

export const NAV_GROUPS: NavGroup[] = ['Monitor', 'Build', 'Insights']

export const NAV_ITEMS: NavItemConfig[] = [
  { view: 'zentrale', label: 'Zentrale', icon: 'home', group: 'Monitor' },
  { view: 'fleet', label: 'Fleet', icon: 'fleet', group: 'Monitor' },
  { view: 'knowhow', label: 'Know-how', icon: 'book', group: 'Monitor' },
  { view: 'github', label: 'GitHub', icon: 'pr', group: 'Monitor' },
  { view: 'pipeline', label: 'Pipeline', icon: 'kanban', group: 'Build' },
  { view: 'schedules', label: 'Schedules', icon: 'clock', group: 'Build' },
  { view: 'insights', label: 'Insights', icon: 'chart', group: 'Insights' },
  { view: 'history', label: 'History', icon: 'history', group: 'Footer', hub: false },
]

// The workspace page stored under ZENTRALE_PAGE_ID keeps its id and stored
// title; the UI calls it the Ops board so it never reads as the Zentrale view.
const OPS_BOARD_TITLE = 'Ops board'

export function viewTitle(view: ActiveView, pages: ReadonlyArray<{ id: string, title: string }> = []): string {
  const id = pageIdOf(view)
  if (id === ZENTRALE_PAGE_ID)
    return OPS_BOARD_TITLE
  if (id !== null)
    return pages.find(p => p.id === id)?.title ?? ''
  return NAV_ITEMS.find(i => i.view === view)?.label ?? ''
}

export function navItemTestId(view: ActiveView): string {
  const id = pageIdOf(view)
  return id !== null ? `nav-page-${id}` : `nav-item-${view}`
}

export function navItemSelector(view: ActiveView): string {
  return `[data-testid="${navItemTestId(view)}"]`
}
