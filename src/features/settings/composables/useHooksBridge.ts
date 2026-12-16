import { ref } from 'vue'

/** GET /api/hooks/bridge (hand-kept parity with Go `hooks.bridgeView`). */
export interface HooksBridge {
  hooks?: 'installed' | 'outdated' | 'missing'
  settingsPath?: string
  error?: string
  /** False under auth.mode=none: only AskUserQuestion is answered here. */
  permissions: boolean
}

// One copy for every agent card: the state only changes on install.
const bridge = ref<HooksBridge | null>(null)
let loading: Promise<void> | null = null

async function load(): Promise<void> {
  const res = await fetch('/api/hooks/bridge')
  if (!res.ok)
    throw new Error(`HTTP ${res.status}`)
  bridge.value = await res.json() as HooksBridge
}

export function useHooksBridge() {
  if (!bridge.value && !loading)
    loading = load().catch(() => {}).finally(() => { loading = null })

  async function install(): Promise<void> {
    const res = await fetch('/api/hooks/install', { method: 'POST' })
    if (!res.ok) {
      const body = await res.json().catch(() => ({})) as { error?: string }
      throw new Error(body.error || `HTTP ${res.status}`)
    }
    await load()
  }

  return { bridge, refresh: load, install }
}
