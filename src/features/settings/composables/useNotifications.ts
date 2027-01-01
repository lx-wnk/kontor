import { ref } from 'vue'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'

export type NotificationChannel = 'desktop' | 'browser' | 'webhook'

/** Outcome of the last delivery (hand-kept parity with Go `notify.Result`). */
export interface NotificationResult {
  at: string
  ok: boolean
  error?: string
}

/** One entry of GET /api/notifications (hand-kept parity with Go `notify.Status`). */
export interface NotificationChannelStatus {
  channel: NotificationChannel
  /** Why the channel cannot work on the computer Kontor runs on. */
  unavailable?: string
  /** Opens the system setting that lifts `unavailable`. */
  settingsUrl?: string
  last?: NotificationResult
}

export function useNotifications() {
  const channels = ref<Partial<Record<NotificationChannel, NotificationChannelStatus>>>({})
  const error = ref<string | null>(null)

  async function refetch(): Promise<void> {
    error.value = null
    try {
      const res = await fetch('/api/notifications')
      if (!res.ok)
        throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
      const list = await res.json() as NotificationChannelStatus[]
      channels.value = Object.fromEntries(list.map(c => [c.channel, c]))
    }
    catch (e) {
      error.value = errorMessage(e, 'Failed to load the notification channels')
    }
  }

  /** Sends a test on one channel, switched on or not. A failed delivery is a result; it does not throw. */
  async function test(channel: NotificationChannel): Promise<void> {
    const res = await fetch('/api/notifications/test', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ channel }),
    })
    if (!res.ok)
      throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
    const last = await res.json() as NotificationResult
    channels.value = { ...channels.value, [channel]: { ...channels.value[channel], channel, last } }
    if (!last.ok)
      await refetch() // a refused permission comes with a link to the setting
  }

  return { channels, error, refetch, test }
}
