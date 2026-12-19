import type { Camera } from './hubCamera'
import type { LabelBox } from './hubCanvas'
import type { ActiveView, CoreView } from '@/composables/useViewState'
import { pageView } from '@/composables/useViewState'
import { viewTitle } from '@/utils/navConfig'
import { toScreen } from './hubCamera'
import { boxesOverlap } from './hubCanvas'
import { LAUNCHER_PX, launcherRingRadius, polar } from './hubGeometry'

export interface Launcher { id: string, label: string, icon: string, kind: 'view' | 'new-page' | 'more', view?: ActiveView }

export const MAX_LAUNCHERS = 8

export function launchersFor(
  items: ReadonlyArray<{ view: CoreView, label: string, icon: string, hub?: false }>,
  pages: ReadonlyArray<{ id: string, title: string }>,
  current: ActiveView,
  max = MAX_LAUNCHERS,
): Launcher[] {
  const views: Launcher[] = [
    ...items.filter(i => i.hub !== false && i.view !== current).map(i => ({ id: i.view, label: i.label, icon: i.icon, kind: 'view' as const, view: i.view })),
    ...pages
      .filter(p => pageView(p.id) !== current)
      .map(p => ({ id: pageView(p.id), label: viewTitle(pageView(p.id), pages), icon: 'layout', kind: 'view' as const, view: pageView(p.id) })),
  ]
  const newPage: Launcher = { id: 'new-page', label: 'New page', icon: 'plus', kind: 'new-page' }
  if (views.length + 1 <= max)
    return [...views, newPage]
  return [...views.slice(0, max - 1), { id: 'more', label: 'More…', icon: 'ellipsis', kind: 'more' }]
}

export function launcherSlotDeg(index: number): number {
  return -67.5 + index * 45
}

const DOCK_X = 30
const DOCK_TOP = 150
const DOCK_STEP = 46

// Where a launcher's centre lands on screen: on the left rail while docked, on its ring slot else.
export function launcherPoint(index: number, docked: boolean, cam: Camera, k0: number, agentRingPx: number, angleDeg = launcherSlotDeg(index)): [number, number] {
  return docked
    ? [DOCK_X, DOCK_TOP + index * DOCK_STEP]
    : toScreen(cam, ...polar(launcherRingRadius(k0, agentRingPx), angleDeg))
}

export function launcherBox(index: number, docked: boolean, cam: Camera, k0: number, agentRingPx: number, angleDeg = launcherSlotDeg(index)): LabelBox {
  const [sx, sy] = launcherPoint(index, docked, cam, k0, agentRingPx, angleDeg)
  return { x: sx - LAUNCHER_PX / 2, y: sy - LAUNCHER_PX / 2, w: LAUNCHER_PX, h: LAUNCHER_PX }
}

const ROTATE_STEP_DEG = 5
const MAX_ROTATE_DEG = 180

// The default slots rotated as one block by the smallest offset clearing every blocked box; null docks.
export function launcherAngles(count: number, ringPx: number, blocked: readonly LabelBox[]): number[] | null {
  const anglesAt = (rotation: number) => Array.from({ length: count }, (_, i) => launcherSlotDeg(i) + rotation)
  const boxAt = (deg: number): LabelBox => {
    const [x, y] = polar(ringPx, deg)
    return { x: x - LAUNCHER_PX / 2, y: y - LAUNCHER_PX / 2, w: LAUNCHER_PX, h: LAUNCHER_PX }
  }
  const clear = (deg: number) => blocked.every(b => !boxesOverlap(boxAt(deg), b))
  const fits = (rotation: number) => anglesAt(rotation).every(clear)
  if (blocked.length === 0 || fits(0))
    return anglesAt(0)
  for (let step = ROTATE_STEP_DEG; step <= MAX_ROTATE_DEG; step += ROTATE_STEP_DEG) {
    if (fits(step))
      return anglesAt(step)
    if (fits(-step))
      return anglesAt(-step)
  }
  return null
}

// The needs-you queue wrapper's layout; HubWidget.vue binds its style from these.
export const QUEUE_TOP_PX = 10
export const QUEUE_MAX_WIDTH_PX = 560
export const QUEUE_SIDE_INSET_PX = 120
export const QUEUE_MAX_HEIGHT_SHARE = 0.45

// The queue at its tallest, from the stage size alone.
export function queueWorstCaseBox(stageWidth: number, stageHeight: number): LabelBox {
  const w = Math.min(QUEUE_MAX_WIDTH_PX, stageWidth - QUEUE_SIDE_INSET_PX)
  return { x: (stageWidth - w) / 2, y: QUEUE_TOP_PX, w, h: stageHeight * QUEUE_MAX_HEIGHT_SHARE }
}

// The zoom-controls column's layout; HubControls.vue binds its style from these.
export const CONTROLS_RIGHT_INSET_PX = 10
export const CONTROLS_BUTTON_PX = 30
export const CONTROLS_GAP_PX = 4
export const CONTROLS_BUTTON_COUNT = 5

// The controls column, vertically centred and right-aligned, from the stage size alone.
export function controlsBox(stageWidth: number, stageHeight: number): LabelBox {
  const h = CONTROLS_BUTTON_COUNT * CONTROLS_BUTTON_PX + (CONTROLS_BUTTON_COUNT - 1) * CONTROLS_GAP_PX
  return { x: stageWidth - CONTROLS_RIGHT_INSET_PX - CONTROLS_BUTTON_PX, y: (stageHeight - h) / 2, w: CONTROLS_BUTTON_PX, h }
}

// The chrome pinned to the stage's bottom corners. HubWidget.vue binds the legend row's position and gap
// from these; HubLegend.vue's button, HubMinimap.vue and HubControls.vue's zoom-level group carry the
// same sizes and inset in their classes.
export const CORNER_INSET_PX = 10
export const LEGEND_ROW_BOTTOM_PX = 48
export const LEGEND_ROW_GAP_PX = 6
export const LEGEND_BUTTON_PX = 30
export const MINIMAP_PX = 108

export interface MeasuredSize { width: number, height: number }

// The legend button with the lens row beside it, the zoom-level group and the minimap. The lens row
// (0 wide while there is no vault) and the level group are text-sized, so they arrive measured.
export function cornerBoxes(stageWidth: number, stageHeight: number, lensRowWidth: number, levelGroup: MeasuredSize): Record<'legendRow' | 'levelGroup' | 'minimap', LabelBox> {
  return {
    legendRow: {
      x: CORNER_INSET_PX,
      y: stageHeight - LEGEND_ROW_BOTTOM_PX - LEGEND_BUTTON_PX,
      w: LEGEND_BUTTON_PX + (lensRowWidth > 0 ? LEGEND_ROW_GAP_PX + lensRowWidth : 0),
      h: LEGEND_BUTTON_PX,
    },
    levelGroup: { x: CORNER_INSET_PX, y: stageHeight - CORNER_INSET_PX - levelGroup.height, w: levelGroup.width, h: levelGroup.height },
    minimap: { x: stageWidth - CORNER_INSET_PX - MINIMAP_PX, y: stageHeight - CORNER_INSET_PX - MINIMAP_PX, w: MINIMAP_PX, h: MINIMAP_PX },
  }
}
