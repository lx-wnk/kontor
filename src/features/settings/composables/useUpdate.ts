import { ref } from 'vue'

/** GET /api/update (hand-kept parity with Go `update.Status`). */
export interface UpdateStatus {
  current: string
  enabled: boolean
  latest?: { version: string, notes: string, url: string, publishedAt: string }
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

export function useUpdate() {
  if (!status.value && !loading)
    loading = call('GET', '/api/update').then(async r => void (status.value = await r.json() as UpdateStatus)).catch(() => {}).finally(() => { loading = null })

  async function check(): Promise<void> {
    status.value = await (await call('POST', '/api/update/check')).json() as UpdateStatus
  }

  /** Installs the release and restarts; the reconnect overlay covers the gap. */
  async function apply(): Promise<void> {
    await call('POST', '/api/update/apply')
  }

  return { status, check, apply }
}
