import type { InsightsSessionRow } from '@/features/insights'

// Hand-kept parity with server/internal/api/insights/history.go.
export interface HistorySessionRow extends Omit<InsightsSessionRow, 'costSource'> {
  /** '' while the server has no usage for the session: cost and agent time are unknown then, not zero. */
  costSource: InsightsSessionRow['costSource'] | ''
  /** Folder the session started in; resuming works only from there. */
  cwd: string
  hasTranscript: boolean
}

export interface HistorySessionsPage {
  rows: HistorySessionRow[]
  total: number
  limit: number
  offset: number
}

const PAGE_SIZE = 50

export async function fetchHistorySessions(query: string, offset: number, signal: AbortSignal): Promise<HistorySessionsPage> {
  const params = new URLSearchParams({ q: query, limit: String(PAGE_SIZE), offset: String(offset) })
  const res = await fetch(`/api/history/sessions?${params}`, { signal })
  if (!res.ok)
    throw new Error(`HTTP ${res.status}`)
  return await res.json() as HistorySessionsPage
}
