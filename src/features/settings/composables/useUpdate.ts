import { ref, watch } from 'vue'
import { savedCount } from './useSettings'

/** GET /api/update (hand-kept parity with Go `update.Status`). */
export interface UpdateStatus {
  current: string
  enabled: boolean
  /** prerelease: a release candidate, offered on the beta channel (`updates.prerelease`). */
  latest?: { version: string, prerelease: boolean, notes: string, url: string, publishedAt: string }
  available: boolean
  /** self: Kontor replaces itself; homebrew/docker: run `command`; manual: download it. */
  method: 'self' | 'homebrew' | 'docker' | 'manual'
  command?: string
  checkedAt?: string
  error?: string
}

const status = ref<UpdateStatus | null>(null)
let loading: Promise<void> | null = null

async function call(method: 'GET' | 'POST', url: string): Promise<Response> {
  const res = await fetch(url, { method })
  if (!res.ok) {
    const body = await res.json().catch(() => ({})) as { error?: string }
    throw new Error(body.error || `HTTP ${res.status}`)
  }
  return res
}

/** GET asks GitHub only when the server's own rules say so (checks on, cache stale or channel switched). */
async function refresh(): Promise<void> {
  status.value = await (await call('GET', '/api/update')).json() as UpdateStatus
}

// A saved setting may be updates.check or updates.prerelease, from the Updates
// switch or from Advanced › Raw keys; the server asks GitHub again only if it must.
watch(savedCount, () => void refresh().catch(() => {}))

export function useUpdate() {
  if (!status.value && !loading)
    loading = refresh().catch(() => {}).finally(() => { loading = null })

  async function check(): Promise<void> {
    status.value = await (await call('POST', '/api/update/check')).json() as UpdateStatus
  }

  /** Installs the release and restarts; the reconnect overlay covers the gap. */
  async function apply(): Promise<void> {
    await call('POST', '/api/update/apply')
  }

  return { status, check, apply }
}
