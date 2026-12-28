import type { ActiveView, CoreView } from '../composables/useViewState'
import { ZENTRALE_PAGE_ID } from '@/features/workspace/layout'
import { pageIdOf, pageView } from '../composables/useViewState'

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

/** Cmd+1 to Cmd+9 in the order of the sidebar, History last; 9 is always the last one. */
export function viewForDigit(digit: number, pages: ReadonlyArray<{ id: string }>): ActiveView | undefined {
  const footer = NAV_ITEMS.filter(i => i.group === 'Footer').map(i => i.view)
  const views: ActiveView[] = [
    ...NAV_GROUPS.flatMap(g => NAV_ITEMS.filter(i => i.group === g).map(i => i.view)),
    ...pages.map(p => pageView(p.id)),
    ...footer,
  ]
  return digit === 9 ? views.at(-1) : views[digit - 1]
}

export function navItemTestId(view: ActiveView): string {
  const id = pageIdOf(view)
  return id !== null ? `nav-page-${id}` : `nav-item-${view}`
}

export function navItemSelector(view: ActiveView): string {
  return `[data-testid="${navItemTestId(view)}"]`
}
