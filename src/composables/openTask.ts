import type { ComputedRef, InjectionKey, Ref } from 'vue'
import type { usePendingPermissions } from './usePendingPermissions'
import type { NextThing } from '@/features/mission'
import type { Agent } from '@/types'

// How a needs-you item opens its task: in the chat, session or plan where it waits (openPlaceOf), else the task.
// App.vue owns navigation and provides this.
export const OPEN_TASK: InjectionKey<(taskId: string) => void> = Symbol('openTask')

// App.vue owns the one usePendingPermissions(tasks) instance and provides it —
// a widget-local call would open a second cache that can disagree with the
// title count while its own fetch is still in flight (one owner per piece of state).
export const PENDING_PERMISSIONS: InjectionKey<ReturnType<typeof usePendingPermissions>> = Symbol('pendingPermissions')

// App.vue ranks once per tick and provides the list; every queue and the hub core read it.
export const NEEDS_YOU: InjectionKey<ComputedRef<NextThing[]>> = Symbol('needsYou')
// The same ranking's finished sessions and tasks: news, not something that waits for the user.
export const FINISHED: InjectionKey<ComputedRef<NextThing[]>> = Symbol('finished')

// Whether that list is complete. An empty list means "all clear" only when it is 'ready'.
export type NeedsYouState = 'loading' | 'failed' | 'ready'
export const NEEDS_YOU_LOAD: InjectionKey<{ state: Ref<NeedsYouState>, retry: () => void }> = Symbol('needsYouLoad')

/** What stands in for "all clear" while it cannot be claimed. */
export const NEEDS_YOU_UNKNOWN: Record<Exclude<NeedsYouState, 'ready'>, string> = {
  loading: 'Checking what needs you…',
  failed: 'Could not load everything that may need you.',
}

// App.vue owns the key handler and provides the focused needs-you key; the queue reads it to highlight the row.
export const NEEDS_YOU_FOCUS: InjectionKey<Ref<string | null>> = Symbol('needsYouFocus')

// Counts the mounted needs-you queues; App.vue's keys act only while one is on screen.
export const NEEDS_YOU_QUEUES: InjectionKey<Ref<number>> = Symbol('needsYouQueues')

// App.vue owns the settings page; everything else opens it through this.
export const OPEN_SETTINGS: InjectionKey<(section?: string) => void> = Symbol('openSettings')

// Whether the settings cover the page: what it draws or hears outside its own element has to stop.
export const PAGE_COVERED: InjectionKey<Readonly<Ref<boolean>>> = Symbol('pageCovered')

// App.vue provides what runs after a prompt reached an agent; PromptInput must not import the mission feature.
export const AGENT_INJECTED: InjectionKey<(agent: Agent) => void> = Symbol('agentInjected')
