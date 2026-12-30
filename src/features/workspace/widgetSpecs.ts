import { shallowRef } from 'vue'

export const WIDGET_IDS = ['kontor', 'hub', 'live-work', 'agents', 'pipeline', 'routines', 'github', 'memory', 'cost-today', 'plan-usage'] as const
export type WidgetId = typeof WIDGET_IDS[number]

export const HUB_WIDGET: WidgetId = 'hub'

export function isWidgetId(id: string): id is WidgetId {
  return (WIDGET_IDS as readonly string[]).includes(id)
}

export interface WidgetSpec {
  id: string
  title: string
  defaultColSpan: number
  defaultRowSpan: number
  minColSpan: number
  minRowSpan: number
}

function spec(id: WidgetId, title: string, def: [number, number], min: [number, number]): WidgetSpec {
  return { id, title, defaultColSpan: def[0], defaultRowSpan: def[1], minColSpan: min[0], minRowSpan: min[1] }
}

// Spans from the Zentrale spec's widget table. Plain data on purpose: the layout
// rules import this without pulling in a single component.
export const WIDGET_SPECS: Record<WidgetId, WidgetSpec> = {
  'kontor': spec('kontor', 'Kontor', [6, 1], [4, 1]),
  'hub': spec('hub', 'Hub', [6, 11], [6, 6]),
  'live-work': spec('live-work', 'Live work', [3, 5], [3, 3]),
  'agents': spec('agents', 'Agents', [3, 3], [3, 2]),
  'pipeline': spec('pipeline', 'Pipeline', [3, 3], [3, 2]),
  'routines': spec('routines', 'Routines', [3, 4], [3, 2]),
  'github': spec('github', 'GitHub', [3, 3], [3, 2]),
  'memory': spec('memory', 'Memory', [3, 3], [3, 2]),
  'cost-today': spec('cost-today', 'Today', [3, 3], [2, 2]),
  'plan-usage': spec('plan-usage', 'Plan usage', [3, 2], [2, 1]),
}

/** Marks a tile the Kontor session wrote. Mirrors WidgetPrefix in server/internal/owntiles/owntiles.go. */
export const OWN_WIDGET_PREFIX = 'own-'
/** Columns and rows. Mirrors OwnTileMinColSpan and OwnTileMinRowSpan in server/internal/settings/widgets.go. */
export const OWN_TILE_MIN = [2, 2] as const

/** The own tiles that exist, by widget id; ownTiles.ts keeps it up to date. */
export const ownSpecs = shallowRef<Record<string, WidgetSpec>>({})

export function isOwnWidget(id: string): boolean {
  return id.startsWith(OWN_WIDGET_PREFIX)
}

export function specOf(widget: string): WidgetSpec | undefined {
  return isWidgetId(widget) ? WIDGET_SPECS[widget] : ownSpecs.value[widget]
}
