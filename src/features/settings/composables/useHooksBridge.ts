import { ref } from 'vue'
import { toast } from '@/composables/useToast'
import { errorMessage } from '@/utils/errorMessage'

/** GET /api/hooks/bridge (hand-kept parity with Go `hooks.bridgeView`). */
export interface HooksBridge {
  hooks?: 'installed' | 'outdated' | 'missing'
  settingsPath?: string
  error?: string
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

/** After an update of Kontor: hooks of an older version stay until the user replaces them. */
export async function offerHooksUpdate(): Promise<void> {
  const { bridge, install } = useHooksBridge()
  await loading
  if (bridge.value?.hooks !== 'outdated')
    return
  toast.offer('Kontor has newer Claude Code hooks than the ones installed.', {
    label: 'Update hooks',
    run: () => void install().then(
      () => toast.success('Hooks updated. Restart running Claude Code sessions to pick them up.'),
      e => toast.error(errorMessage(e, 'Could not update the hooks')),
    ),
  })
}
