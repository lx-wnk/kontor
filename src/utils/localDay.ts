import { formatDate } from '@vueuse/core'

const DAY_MS = 86_400_000

/** The start of "all time" in a from date. */
export const ALL_TIME_FROM = '2000-01-01'

/** The local calendar day as YYYY-MM-DD, the key the server stores usage under. */
export function localDay(d = new Date()): string {
  return formatDate(d, 'YYYY-MM-DD')
}

/** The last n local days, today included. */
export function lastDays(n: number, today = new Date()): { from: string, to: string } {
  return { from: localDay(new Date(today.getFullYear(), today.getMonth(), today.getDate() - (n - 1))), to: localDay(today) }
}

/**
 * Every day of a cost summary, those without usage included. All time starts at
 * the first day with data. Empty when the period has no data at all.
 */
export function summaryDays(s: { from: string, to: string, byDay: { day: string }[] }): string[] {
  if (!s.byDay.length)
    return []
  const days: string[] = []
  // UTC on both sides: plain dates, so no clock change can skip or repeat one.
  const end = Date.parse(s.to)
  for (let t = Date.parse(s.from === ALL_TIME_FROM ? s.byDay[0].day : s.from); t <= end; t += DAY_MS)
    days.push(new Date(t).toISOString().slice(0, 10))
  return days
}
