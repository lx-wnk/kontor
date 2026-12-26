import type { ActiveView } from './useViewState'
import type { NextKind, NextThing } from '@/features/mission'
import type { Agent } from '@/types'
import { DOCKED_KINDS } from '@/features/mission'
import { attentionFor } from '@/utils/attention'

export interface NeedsYouPlacement {
  strip: boolean
  kinds?: readonly NextKind[]
}

// error: the error line replaces the page, and with it the hub or the triage band.
// fleet: its triage band shows what agents ask, not what pipeline tasks wait for.
// zentrale: its own Needs you card lists every kind.
// pageHasHub: the hub docks the queue itself
export function needsYouPlacement({ view, pageHasHub, error }: { view: ActiveView, pageHasHub: boolean, error: boolean }): NeedsYouPlacement {
  if (error)
    return { strip: true }
  if (view === 'fleet')
    return { strip: true, kinds: ['task_waiting', 'plan', 'task_failed'] }
  if (view === 'zentrale')
    return { strip: false }
  return pageHasHub ? { strip: false, kinds: DOCKED_KINDS } : { strip: true }
}

// Exactly the list the queue renders on this view, so a key never acts on a card that is not on screen.
export function triageListFor(needsYou: readonly NextThing[], placement: NeedsYouPlacement): NextThing[] {
  const kinds = placement.kinds
  return kinds ? needsYou.filter(t => kinds.includes(t.kind)) : [...needsYou]
}

/** The agents Fleet's triage band shows: a failed or silent agent whose task is already listed above it is left out. */
export function bandAgents(agents: readonly Agent[], needsYou: readonly NextThing[]): Agent[] {
  const listed = new Set(needsYou.filter(t => t.kind === 'task_waiting' || t.kind === 'task_failed').map(t => t.taskId))
  return agents.filter(a => !a.pipelineTaskId || !listed.has(a.pipelineTaskId) || attentionFor(a, null)?.kind === 'permission')
}

export function triageKeysActive(queueCount: number, list: readonly NextThing[]): boolean {
  return queueCount > 0 && list.length > 0
}
