import type { NextThing } from './useNextThing'
import type { Agent } from '@/types'
import { computed, ref, shallowRef } from 'vue'
import { createSseResource } from '@/composables/useSseResource'
import { toast } from '@/composables/useToast'
import { agentOutcome, outcomeKey } from './useNextThing'

interface AttentionMark {
  key: string
  seenThrough: string
  /** Set for "later": the item is shown again from then on. */
  until?: string
}

interface AttentionMarksResponse {
  baseline: string
  marks: AttentionMark[]
}

type AttentionEvent = { type: 'attention_marked', mark: AttentionMark } | { type: 'attention_ready' }

const stored = shallowRef<ReadonlyMap<string, AttentionMark>>(new Map())
const now = ref(Date.now())
/** What hides an item right now: key to seenThrough, without the marks whose time has come. */
const marks = computed<ReadonlyMap<string, string>>(() => new Map(
  [...stored.value.values()].filter(m => !m.until || Date.parse(m.until) > now.value).map(m => [m.key, m.seenThrough]),
))
const baseline = ref<string | null>(null)
const failed = ref(false)

function covers(seen: string | undefined, since: string): boolean {
  return seen !== undefined && Date.parse(seen) >= Date.parse(since)
}

// The server's rule (Mark in attention_mark_repo.go): newer wins, and at the same time the last word on until does.
function changes(mark: AttentionMark): boolean {
  const old = stored.value.get(mark.key)
  if (!old || !covers(old.seenThrough, mark.seenThrough))
    return true
  return covers(mark.seenThrough, old.seenThrough) && Date.parse(old.until ?? '') !== Date.parse(mark.until ?? '') && !!(old.until || mark.until)
}

let timer: ReturnType<typeof setTimeout> | undefined
// setTimeout takes no more than about 24 days; an earlier wake-up only looks again.
const MAX_WAIT_MS = 86_400_000

function setMarks(next: ReadonlyMap<string, AttentionMark>): void {
  stored.value = next
  now.value = Date.now()
  clearTimeout(timer)
  const due = Math.min(...[...next.values()].map(m => Date.parse(m.until ?? '')).filter(at => at > now.value))
  if (due !== Infinity)
    timer = setTimeout(setMarks, Math.min(due - now.value, MAX_WAIT_MS), stored.value)
}

function applyMark(mark: AttentionMark): void {
  if (changes(mark))
    setMarks(new Map(stored.value).set(mark.key, mark))
}

async function fetchMarks(): Promise<void> {
  try {
    const res = await fetch('/api/attention/marks')
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    const body = await res.json() as AttentionMarksResponse
    baseline.value = body.baseline
    const next = new Map(stored.value)
    for (const m of body.marks) {
      if (changes(m))
        next.set(m.key, m)
    }
    setMarks(next)
    failed.value = false
  }
  catch {
    // the next attention_ready refetches
    failed.value = true
  }
}

function handleMessage(data: string): void {
  try {
    const event = JSON.parse(data) as AttentionEvent
    if (event.type === 'attention_marked')
      applyMark(event.mark)
    else
      void fetchMarks()
  }
  catch {}
}

// Marks lower the needs-you count in the tab title, so a hidden tab keeps polling them.
const sse = createSseResource({
  topic: 'attention',
  fetchInitial: fetchMarks,
  onMessage: handleMessage,
  pollWhenHidden: true,
  snapshotOnConnect: true,
})

/** Hides an item until its source posts something new, with until only until then. */
export async function markSeen(key: string, since: string, until?: string): Promise<void> {
  const mark = { key, seenThrough: since, until }
  if (!changes(mark))
    return
  const previous = stored.value.get(key)
  applyMark(mark)
  try {
    const res = await fetch('/api/attention/marks', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(mark),
    })
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
  }
  catch {
    if (stored.value.get(key) === mark) {
      const next = new Map(stored.value)
      if (previous === undefined)
        next.delete(key)
      else
        next.set(key, previous)
      setMarks(next)
    }
    toast.error('Could not put that away')
  }
}

export function markOutcomeSeen(agent: Agent, outcome: 'failed' | 'finished'): Promise<void> {
  if (agentOutcome(agent) !== outcome)
    return Promise.resolve()
  return markSeen(outcomeKey(outcome, agent.sessionId), agent.lastActivity)
}

export function isPutAway(t: NextThing, marked: ReadonlyMap<string, string>, base: string | null): boolean {
  if (covers(marked.get(t.key), t.since))
    return true
  if (t.kind !== 'failed' && t.kind !== 'finished')
    return false
  return base === null || Date.parse(t.since) <= Date.parse(base)
}

export function visibleNextThings(list: NextThing[], marked: ReadonlyMap<string, string>, base: string | null): NextThing[] {
  return list.filter(t => !isPutAway(t, marked, base))
}

export function useAttentionMarks() {
  return { marks, baseline, failed, refetch: fetchMarks, start: sse.startStream }
}
