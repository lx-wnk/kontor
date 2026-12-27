import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { formatRelativeActivity, formatUptime, secondsSince } from '@/utils/format'
import { createSseResource } from './useSseResource'

export interface UsageWindow { usedPct: number, resetsAt: string }
interface Sample { fiveHour?: UsageWindow | null, sevenDay?: UsageWindow | null, sampledAt: string }
interface Summary { accounts: Record<string, Sample> | null, staleMinutes: number }

const HOUR_MS = 3_600_000
const WINDOWS = [
  { key: 'fiveHour', label: '5h', length: 5 * HOUR_MS },
  { key: 'sevenDay', label: 'Week', length: 7 * 24 * HOUR_MS },
] as const
/** Share of a window that must have passed: before, a single prompt decides the forecast. */
const MIN_ELAPSED = 0.05
const TICK_MS = 60_000

export interface LimitForecast {
  /** Used at the reset if the pace stays the same; above 100 the limit comes first. */
  pctAtReset: number
  /** When the limit is reached, in epoch ms; null when the window resets first. */
  fullAt: number | null
}

/**
 * Where a limit window ends up at the pace it has had since it started: the
 * reported percentage over the time that had passed when it was reported.
 */
export function forecastLimit(w: UsageWindow, length: number, sampledAt: number, now: number): LimitForecast | null {
  const resetsAt = Date.parse(w.resetsAt)
  const start = resetsAt - length
  const elapsed = sampledAt - start
  if (!(resetsAt > now) || !(elapsed >= length * MIN_ELAPSED))
    return null
  const pctAtReset = w.usedPct * length / elapsed
  return { pctAtReset, fullAt: pctAtReset > 100 ? start + elapsed * 100 / w.usedPct : null }
}

function forecastText(usedPct: number, f: LimitForecast | null, now: number): string | null {
  if (usedPct >= 100)
    return 'limit reached'
  if (!f)
    return null
  // The pace is an average, so the moment can pass with the limit not reached yet.
  if (f.fullAt !== null)
    return `full in ~${formatUptime(Math.max(60, Math.floor((f.fullAt - now) / 1000)))}`
  return `~${Math.round(f.pctAtReset)}% at reset`
}

/** The limits of each Claude account, as Claude Code last reported them to the statusline hook. */
export function usePlanUsage() {
  const summary = ref<Summary | null>(null)
  const failed = ref(false)
  const now = ref(Date.now())

  const rows = computed(() => Object.entries(summary.value?.accounts ?? {}).map(([dir, sample]) => {
    const age = secondsSince(sample.sampledAt, now.value)
    return {
      dir,
      name: dir.split('/').filter(Boolean).pop() ?? dir,
      asOf: formatRelativeActivity(age),
      stale: age !== null && age > (summary.value?.staleMinutes ?? Infinity) * 60,
      windows: WINDOWS.map(({ key, label, length }) => {
        const w = sample[key]
        if (!w)
          return { key, label, present: false as const }
        const resetsIn = Math.max(0, Math.floor((Date.parse(w.resetsAt) - now.value) / 1000))
        const reached = w.usedPct >= 100 && resetsIn > 0
        const forecast = forecastLimit(w, length, Date.parse(sample.sampledAt), now.value)
        return {
          key,
          label,
          present: true as const,
          usedPct: w.usedPct,
          countdown: formatUptime(resetsIn),
          forecast: resetsIn > 0 ? forecastText(w.usedPct, forecast, now.value) : null,
          /** When the limit stops work before the reset; null when it does not. */
          fullAt: reached ? 0 : forecast?.fullAt ?? null,
        }
      }),
    }
  }))

  async function fetchSummary() {
    try {
      const res = await fetch('/api/plan-usage')
      if (!res.ok)
        throw new Error(`HTTP ${res.status}`)
      summary.value = await res.json()
      failed.value = false
    }
    catch {
      failed.value = true
    }
  }

  const sse = createSseResource({
    topic: 'plan-usage',
    fetchInitial: fetchSummary,
    onMessage(data) {
      try {
        const msg = JSON.parse(data)
        if (msg.type === 'plan_usage_updated') {
          summary.value = msg.payload
          failed.value = false
        }
      }
      catch {
        // ignore malformed messages
      }
    },
    snapshotOnConnect: true,
  })
  let timer: ReturnType<typeof setInterval> | undefined

  onMounted(() => {
    sse.startStream()
    timer = setInterval(() => (now.value = Date.now()), TICK_MS)
  })

  onBeforeUnmount(() => {
    sse.stopStream()
    clearInterval(timer)
  })

  return { rows, loaded: computed(() => summary.value !== null), failed }
}
