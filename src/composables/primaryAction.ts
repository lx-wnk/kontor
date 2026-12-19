import type { CoreView } from './useViewState'
import { getCurrentScope, onScopeDispose } from 'vue'

// The topbar owns the button; the view that knows what it does owns the action.
const listeners = new Map<CoreView, Set<() => void>>()

/** Runs the primary action of `view`; false when no mounted view listens for it. */
export function requestPrimary(view: CoreView): boolean {
  const fns = listeners.get(view)
  if (!fns?.size)
    return false
  for (const fn of [...fns])
    fn()
  return true
}

/** Listens for `view`'s primary action until the calling component (scope) ends. */
export function onPrimary(view: CoreView, fn: () => void): () => void {
  let fns = listeners.get(view)
  if (!fns)
    listeners.set(view, fns = new Set())
  fns.add(fn)
  const stop = () => fns.delete(fn)
  if (getCurrentScope())
    onScopeDispose(stop)
  return stop
}
