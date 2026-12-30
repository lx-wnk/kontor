import type { WidgetSpec } from './widgetSpecs'
import { ref } from 'vue'
import { postDecision } from '@/composables/usePairing'
import { toast } from '@/composables/useToast'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'
import { OWN_TILE_MIN, OWN_WIDGET_PREFIX, ownSpecs } from './widgetSpecs'

/** Hand-kept parity with versionView in server/internal/api/owntiles/handler.go. */
export interface OwnTileVersion {
  id: string
  n: number
  title: string
  /** Names of TILE_SOURCES. */
  reads: string[]
  colSpan: number
  rowSpan: number
  at: string
  approvedAt?: string
}

/** Hand-kept parity with tileView in server/internal/api/owntiles/handler.go. */
export interface OwnTile {
  id: string
  /** The version shown; empty while none is. */
  active: string
  /** Newest first, never empty. */
  versions: OwnTileVersion[]
}

const ENABLED_SETTING = 'workspace.ownTiles'

const tiles = ref<OwnTile[]>([])
const enabled = ref(true)
const loaded = ref(false)
const error = ref<string | null>(null)
/** The tile whose review dialog is open. */
const reviewing = ref<string | null>(null)

export function shownVersion(t: OwnTile): OwnTileVersion | undefined {
  return t.versions.find(v => v.id === t.active)
}

/** The newest version while nobody has decided about it. */
export function waitingVersion(t: OwnTile): OwnTileVersion | undefined {
  return t.versions[0].approvedAt ? undefined : t.versions[0]
}

export function ownTileTitle(t: OwnTile): string {
  return (shownVersion(t) ?? t.versions[0]).title
}

function specFor(t: OwnTile): WidgetSpec {
  const v = shownVersion(t) ?? t.versions[0]
  return { id: OWN_WIDGET_PREFIX + t.id, title: v.title, defaultColSpan: v.colSpan, defaultRowSpan: v.rowSpan, minColSpan: OWN_TILE_MIN[0], minRowSpan: OWN_TILE_MIN[1] }
}

let latest = 0

async function refetch(): Promise<void> {
  const mine = ++latest
  try {
    const res = await fetchWithRateLimitRetry('/api/own-tiles')
    if (!res.ok)
      throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
    const body = await res.json() as { enabled: boolean, tiles: OwnTile[] }
    if (mine !== latest)
      return
    tiles.value = body.tiles
    enabled.value = body.enabled
    ownSpecs.value = Object.fromEntries(body.tiles.map(t => [OWN_WIDGET_PREFIX + t.id, specFor(t)]))
    error.value = null
    loaded.value = true
  }
  catch (e) {
    if (mine === latest)
      error.value = errorMessage(e, 'Your own tiles could not be loaded')
  }
}

async function send(request: Promise<Response>, failed: string): Promise<boolean> {
  try {
    const res = await request
    if (!res.ok)
      throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
    return true
  }
  catch (e) {
    toast.error(errorMessage(e, failed))
    return false
  }
  finally {
    await refetch()
  }
}

const url = (id: string, rest: string) => `/api/own-tiles/${id}/${rest}`

export function useOwnTiles() {
  return {
    tiles,
    enabled,
    loaded,
    error,
    reviewing,
    refetch,
    approve: (id: string, version: string) => send(postDecision(url(id, `versions/${version}/approve`), {}), 'The tile could not be approved'),
    discard: (id: string, version: string) => send(fetch(url(id, `versions/${version}/discard`), { method: 'POST' }), 'The version could not be discarded'),
    turnOff: (id: string) => send(fetch(url(id, 'off'), { method: 'POST' }), 'The tile could not be turned off'),
    remove: (id: string) => send(postDecision(url(id, 'delete'), {}), 'The tile could not be deleted'),
    setEnabled: (on: boolean) => send(fetch(`/api/settings/${ENABLED_SETTING}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ value: String(on) }),
    }), 'The setting could not be saved'),
  }
}
