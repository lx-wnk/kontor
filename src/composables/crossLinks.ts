import { ref } from 'vue'
import { useViewState } from './useViewState'

// Set by the caller, read and cleared by the target view once it has shown the item.
export const fleetFocusKey = ref<string | null>(null)
export const noteFocusPath = ref<string | null>(null)

export function openFleetAgent(key: string): void {
  fleetFocusKey.value = key
  useViewState().activeView.value = 'fleet'
}

export function openNote(path: string): void {
  noteFocusPath.value = path
  useViewState().activeView.value = 'knowhow'
}
