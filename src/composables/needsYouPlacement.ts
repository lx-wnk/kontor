import type { ActiveView } from './useViewState'
import type { NextKind, NextThing } from '@/features/mission'
import type { Agent } from '@/types'
import { ref } from 'vue'
import { attentionFor } from '@/utils/attention'

export interface NeedsYouPlacement {
  strip: boolean
  kinds?: readonly NextKind[]
}

/** What Fleet's strip lists: its triage band shows the agents, not what pipeline tasks wait for. */
export const FLEET_KINDS: readonly NextKind[] = ['mail', 'task_waiting', 'plan', 'task_failed']

/** Whether Fleet shows one session: its triage band is off screen then, so no key may act on it. */
export const fleetSessionOpen = ref(false)

// error: the error line replaces the page, and with it the hub or the triage band.
// zentrale: its own Needs you card lists them.
// pageHasHub: the hub docks the queue itself
export function needsYouPlacement({ view, pageHasHub, error }: { view: ActiveView, pageHasHub: boolean, error: boolean }): NeedsYouPlacement {
  if (error)
    return { strip: true }
  if (view === 'fleet')
    return { strip: true, kinds: FLEET_KINDS }
  return { strip: view !== 'zentrale' && !pageHasHub }
}

// Exactly the list the queue renders on this view, so a key never acts on a card that is not on screen.
export function triageListFor(needsYou: readonly NextThing[], placement: NeedsYouPlacement): NextThing[] {
  const kinds = placement.kinds
  return kinds ? needsYou.filter(t => kinds.includes(t.kind)) : [...needsYou]
}

/**
 * The agents Fleet's triage band shows: a failed or silent agent whose task is a needs-you item is left out.
 * Takes the ranking before put-away marks, so putting the task away does not bring its agent back.
 */
export function bandAgents(agents: readonly Agent[], ranked: readonly NextThing[]): Agent[] {
  const listed = new Set(ranked.filter(t => t.kind === 'mail' || t.kind === 'task_waiting' || t.kind === 'task_failed').map(t => t.taskId))
  return agents.filter(a => !a.pipelineTaskId || !listed.has(a.pipelineTaskId) || attentionFor(a, null)?.kind === 'permission')
}

export function triageKeysActive(queueCount: number, list: readonly NextThing[]): boolean {
  return queueCount > 0 && list.length > 0
}
