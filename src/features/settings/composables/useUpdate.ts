import { ref, watch } from 'vue'
import { useServerReconnect } from '@/composables/useServerReconnect'
import { toast } from '@/composables/useToast'
import { savedCount } from './useSettings'

/** GET /api/update (hand-kept parity with Go `update.Status`). */
export interface UpdateStatus {
  current: string
  enabled: boolean
  /** prerelease: a release candidate, offered on the beta channel (`updates.prerelease`). */
  latest?: { version: string, prerelease: boolean, notes: string, url: string, publishedAt: string }
  available: boolean
  /** The user skipped `latest` (`updates.skipped`). */
  skipped: boolean
  /** self: Kontor replaces itself; homebrew/docker: run `command`; manual: download it, `reason` says why. */
  method: 'self' | 'homebrew' | 'docker' | 'manual'
  command?: string
  reason?: string
  checkedAt?: string
  error?: string
  progress?: UpdateProgress
}

/** The running update, or the one that failed last (hand-kept parity with Go `update.Progress`). */
export interface UpdateProgress {
  state: 'downloading' | 'checking' | 'installing' | 'restarting' | 'failed'
  version: string
  /** Bytes; `total` is 0 when unknown. */
  done: number
  total: number
  error?: string
}

const PROGRESS_POLL_MS = 500
// The version last asked for, so the page that comes up after the restart can confirm it.
const REQUESTED_KEY = 'kontor-update-requested'

const status = ref<UpdateStatus | null>(null)
const dialogOpen = ref(false)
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

async function load(): Promise<void> {
  await refresh()
  if (status.value && localStorage.getItem(REQUESTED_KEY) === status.value.current) {
    localStorage.removeItem(REQUESTED_KEY)
    toast.success(`Kontor was updated to ${status.value.current}.`)
  }
}

let following = false

/** Polls the running update until it ends; after the restart the page reloads. */
async function follow(): Promise<void> {
  if (following)
    return
  following = true
  const { beginReconnect } = useServerReconnect()
  const before = status.value?.current
  try {
    for (;;) {
      try {
        await refresh()
      }
      catch (e) {
        // fetch rejects with a TypeError when nobody listens; any other error is an answer.
        if (e instanceof TypeError)
          return beginReconnect(true)
      }
      const s = status.value
      if (s && before && s.current !== before) // restarted between two polls
        return beginReconnect(true)
      if (!s?.progress || s.progress.state === 'failed')
        return
      await new Promise(resolve => setTimeout(resolve, PROGRESS_POLL_MS))
    }
  }
  finally {
    following = false
  }
}

// A saved setting may be updates.check or updates.prerelease, from the Updates
// switch or from Advanced › Raw keys; the server asks GitHub again only if it must.
watch(savedCount, () => void refresh().catch(() => {}))

export function useUpdate() {
  if (!status.value && !loading)
    loading = load().catch(() => {}).finally(() => { loading = null })

  async function check(): Promise<void> {
    status.value = await (await call('POST', '/api/update/check')).json() as UpdateStatus
  }

  /** Starts the update; the reconnect overlay covers the restart. */
  async function apply(): Promise<void> {
    await call('POST', '/api/update/apply')
    localStorage.setItem(REQUESTED_KEY, status.value?.latest?.version ?? '')
    await follow()
  }

  async function cancel(): Promise<void> {
    await call('POST', '/api/update/cancel')
    await refresh()
  }

  return { status, dialogOpen, check, apply, cancel, follow }
}
