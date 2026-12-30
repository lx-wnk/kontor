import type { SettingView } from './useSettings'
import { ref } from 'vue'
import { createSseResource } from '@/composables/useSseResource'
import { applySharedTheme } from '@/composables/useTheme'
import { dismiss, toast } from '@/composables/useToast'
import { useOwnTiles, useWorkspace } from '@/features/workspace'
import { errorMessage } from '@/utils/errorMessage'
import { PALETTES } from '@/utils/themes'
import { SETTING_LABELS } from '../settingLabels'
import { changedElsewhere } from './useSettings'

const LAYOUT_KEY = 'workspace.layout'
const TOAST_MS = 20_000

/** Hand-kept parity with changeView in server/internal/api/settings/handler.go. A layout change carries no values. */
export interface SettingChange {
  id: string
  key: string
  before: string
  after: string
  by: 'session' | 'you'
  at: string
  undoes?: string
  state: 'active' | 'undone' | 'replaced'
}

/** Hand-kept parity with SettingsEvent in server/internal/sse/typed_broadcaster.go. */
type SettingsEvent
  = | { type: 'setting_changed', change: SettingChange }
    | { type: 'own_tile_changed', tile: { id: string, title: string, proposed: boolean } }

const changes = ref<SettingChange[]>([])
const error = ref<string | null>(null)

function valueLabel(key: string, value: string): string {
  if (key.startsWith('notify.'))
    return value === 'true' ? 'on' : 'off'
  if (key.startsWith('appearance.')) {
    if (!value)
      return 'each browser\'s own'
    return PALETTES.find(p => p.id === value)?.label ?? value[0].toUpperCase() + value.slice(1)
  }
  return Number.isFinite(Number(value)) ? Number(value).toLocaleString() : value
}

/** "Mode: Light → Dark", or only the name for a layout. */
export function describeChange(c: SettingChange): string {
  const label = SETTING_LABELS[c.key]?.label ?? c.key
  return c.key === LAYOUT_KEY ? label : `${label}: ${valueLabel(c.key, c.before)} → ${valueLabel(c.key, c.after)}`
}

async function refetch(): Promise<void> {
  try {
    const res = await fetch('/api/settings/changes')
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    changes.value = await res.json()
    error.value = null
  }
  catch (e) {
    error.value = errorMessage(e, 'Failed to load the changes')
  }
}

// The server announces the undo like any other change; that event updates the page.
async function undo(id: string): Promise<void> {
  try {
    const res = await fetch(`/api/settings/changes/${id}/undo`, { method: 'POST' })
    if (!res.ok) {
      const body = await res.json().catch(() => ({})) as { error?: string }
      throw new Error(body.error || `HTTP ${res.status}`)
    }
  }
  catch (e) {
    toast.error(errorMessage(e, 'Could not undo the change'))
  }
}

let shownChange = ''
let shownToast = ''

function announce(c: SettingChange) {
  if (c.by !== 'session' || c.undoes || c.id === shownChange)
    return
  shownChange = c.id
  dismiss(shownToast) // several changes in a row: the newest one shows, Settings lists all
  shownToast = toast.offer(`The Kontor session changed ${describeChange(c)}`, { label: 'Undo', run: () => void undo(c.id) }, TOAST_MS)
}

function ownTileChanged(tile: { id: string, title: string, proposed: boolean }) {
  const own = useOwnTiles()
  void own.refetch()
  if (tile.proposed)
    toast.offer(`The Kontor session built the tile ${tile.title}. It waits for your approval.`, { label: 'Review', run: () => (own.reviewing.value = tile.id) }, TOAST_MS)
}

function handleMessage(data: string) {
  let event: SettingsEvent
  try {
    event = JSON.parse(data) as SettingsEvent
  }
  catch {
    return
  }
  if (event.type === 'own_tile_changed') {
    ownTileChanged(event.tile)
    return
  }
  const c = event.change
  if (c.key === LAYOUT_KEY)
    void useWorkspace().refresh()
  else if (c.key.startsWith('appearance.'))
    applySharedTheme(c.key, c.after)
  else
    changedElsewhere.value = { key: c.key, value: c.after }
  announce(c)
  void refetch()
}

// Also after each connect: what changed while the stream was not open was announced to nobody here.
async function fetchShared(): Promise<void> {
  void useOwnTiles().refetch()
  void useWorkspace().refresh()
  try {
    const res = await fetch('/api/settings')
    if (!res.ok)
      return
    for (const s of await res.json() as SettingView[]) {
      if (s.key.startsWith('appearance.'))
        applySharedTheme(s.key, s.value)
    }
  }
  catch {
    // the theme from the last visit stays; the next connect asks again
  }
}

const sse = createSseResource({ topic: 'settings', fetchInitial: fetchShared, onMessage: handleMessage })

export function useSettingChanges() {
  return { changes, error, refetch, undo, start: sse.startStream, stop: sse.stopStream }
}
