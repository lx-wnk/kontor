import type { NextKind, NextThing } from '../composables/useNextThing'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { watch } from 'vue'
import { MockEventSource } from '@/test/mockEventSource'
import { isPutAway, visibleNextThings } from '../composables/useAttentionMarks'

type Marks = typeof import('../composables/useAttentionMarks')

async function freshMarks(): Promise<Marks> {
  vi.resetModules()
  return await import('../composables/useAttentionMarks')
}

const toastError = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useToast', () => ({ toast: { error: toastError } }))

function item(kind: NextKind, key: string, since: string): NextThing {
  return { kind, key, since } as NextThing
}

const T = '2026-11-19T10:00:00Z'

describe('isPutAway', () => {
  const marks = new Map([['permission:a', T]])

  it('hides when the mark covers since', () => {
    expect(isPutAway(item('permission', 'permission:a', T), marks, null)).toBe(true)
  })

  it('shows when since is newer than the mark', () => {
    expect(isPutAway(item('permission', 'permission:a', '2026-11-19T10:00:01Z'), marks, null)).toBe(false)
  })

  it('shows without a mark', () => {
    expect(isPutAway(item('permission', 'permission:b', T), marks, null)).toBe(false)
  })

  it('compares a nanosecond mark by instant', () => {
    const nanos = new Map([['permission:a', '2026-11-19T10:00:00.000000000Z']])
    expect(isPutAway(item('permission', 'permission:a', T), nanos, null)).toBe(true)
  })

  it('does not hide an item whose since is unparseable', () => {
    expect(isPutAway(item('permission', 'permission:a', 'garbage'), marks, null)).toBe(false)
  })

  it('hides failed and finished at or before the baseline', () => {
    const none = new Map<string, string>()
    expect(isPutAway(item('finished', 'finished:1', '2026-11-19T09:59:59Z'), none, T)).toBe(true)
    expect(isPutAway(item('finished', 'finished:2', '2026-11-19T10:00:01Z'), none, T)).toBe(false)
    expect(isPutAway(item('failed', 'failed:1', T), none, T)).toBe(true)
    expect(isPutAway(item('permission', 'permission:1', '2026-11-19T09:00:00Z'), none, T)).toBe(false)
  })

  it('shows failed and finished with an unparseable since once the baseline is loaded', () => {
    expect(isPutAway(item('failed', 'failed:1', 'garbage'), new Map(), T)).toBe(false)
  })

  it('hides failed and finished while the baseline is not loaded', () => {
    const none = new Map<string, string>()
    expect(isPutAway(item('finished', 'finished:1', T), none, null)).toBe(true)
    expect(isPutAway(item('failed', 'failed:1', T), none, null)).toBe(true)
    expect(isPutAway(item('permission', 'permission:1', T), none, null)).toBe(false)
  })
})

describe('visibleNextThings', () => {
  it('brings a task that was put away back when it stops again, whatever the baseline', () => {
    const marks = new Map([['task:t1', T]])
    expect(visibleNextThings([item('task_failed', 'task:t1', T)], marks, T)).toEqual([])
    const again = item('task_failed', 'task:t1', '2026-11-19T10:05:00Z')
    expect(visibleNextThings([again], marks, '2026-12-01T00:00:00Z')).toEqual([again])
  })

  it('drops only the marked item', () => {
    const list = [item('permission', 'permission:a', T), item('plan', 'plan:b', T), item('question', 'question:c', T)]
    const out = visibleNextThings(list, new Map([['plan:b', T]]), null)
    expect(out.map(t => t.key)).toEqual(['permission:a', 'question:c'])
  })
})

describe('markSeen', () => {
  let markSeen: Marks['markSeen']
  let marks: ReturnType<Marks['useAttentionMarks']>['marks']

  beforeEach(async () => {
    toastError.mockClear()
    const mod = await freshMarks()
    markSeen = mod.markSeen
    marks = mod.useAttentionMarks().marks
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sets the mark before the request resolves and PUTs it', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true })
    vi.stubGlobal('fetch', fetchMock)
    const p = markSeen('failed:s1', T)
    expect(marks.value.get('failed:s1')).toBe(T)
    await p
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/attention/marks')
    expect(init.method).toBe('PUT')
    expect(init.body).toBe('{"key":"failed:s1","seenThrough":"2026-11-19T10:00:00Z"}')
  })

  it('brings a "later" item back at its time, and takes a new word on it', async () => {
    vi.useFakeTimers({ now: Date.parse('2026-11-19T12:00:00Z') })
    try {
      const fetchMock = vi.fn().mockResolvedValue({ ok: true })
      vi.stubGlobal('fetch', fetchMock)
      const hidden = () => marks.value.has('mail:m1')
      await markSeen('mail:m1', T, '2026-11-19T13:00:00Z')
      expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ key: 'mail:m1', seenThrough: T, until: '2026-11-19T13:00:00Z' })
      expect(hidden()).toBe(true)
      vi.advanceTimersByTime(3_600_000)
      expect(hidden()).toBe(false)
      // Two days: longer than one timer.
      await markSeen('mail:m1', T, '2026-11-21T13:00:00Z')
      vi.advanceTimersByTime(47 * 3_600_000)
      expect(hidden()).toBe(true)
      vi.advanceTimersByTime(3_600_000)
      expect(hidden()).toBe(false)
      await markSeen('mail:m1', T)
      expect(hidden()).toBe(true)
      expect(fetchMock).toHaveBeenCalledTimes(3)
    }
    finally {
      vi.useRealTimers()
    }
  })

  it('restores the previous map and toasts on a server error', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 500 }))
    await markSeen('failed:s2', T)
    expect(marks.value.has('failed:s2')).toBe(false)
    expect(toastError).toHaveBeenCalledTimes(1)
    expect(toastError).toHaveBeenCalledWith('Could not put that away')
  })

  it('restores the previous map and toasts when fetch throws', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')))
    await markSeen('failed:s3', T)
    expect(marks.value.has('failed:s3')).toBe(false)
    expect(toastError).toHaveBeenCalledTimes(1)
  })
})

describe('a failed marks load', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('is reported until a load works', async () => {
    const { failed, refetch } = (await freshMarks()).useAttentionMarks()
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: false, status: 500 }))
    await refetch()
    expect(failed.value).toBe(true)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok: true, json: async () => ({ baseline: T, marks: [] }) }))
    await refetch()
    expect(failed.value).toBe(false)
  })
})

describe('newest mark wins', () => {
  let markSeen: Marks['markSeen']
  let marks: ReturnType<Marks['useAttentionMarks']>['marks']
  let start: () => void
  const OLD = '2026-11-19T09:00:00Z'
  const NEW = '2026-11-19T11:00:00Z'

  beforeEach(async () => {
    toastError.mockClear()
    MockEventSource.instances = []
    vi.stubGlobal('EventSource', MockEventSource)
    const mod = await freshMarks()
    markSeen = mod.markSeen
    ;({ marks, start } = mod.useAttentionMarks())
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  function emit(key: string, seenThrough: string) {
    MockEventSource.instances.at(-1)!.emit('attention', { type: 'attention_marked', mark: { key, seenThrough } })
  }

  it('keeps a mark for another key that arrived while a PUT failed', async () => {
    let reject!: (e: Error) => void
    const fetchMock = vi.fn()
      .mockResolvedValueOnce({ ok: true, json: () => Promise.resolve({ baseline: T, marks: [] }) })
      .mockReturnValueOnce(new Promise((_, r) => { reject = r }))
    vi.stubGlobal('fetch', fetchMock)
    start()
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    const p = markSeen('failed:a1', T)
    emit('other:a1', NEW)
    reject(new Error('offline'))
    await p
    expect(marks.value.has('failed:a1')).toBe(false)
    expect(marks.value.get('other:a1')).toBe(NEW)
  })

  it('ignores an older seenThrough from the stream', () => {
    vi.stubGlobal('fetch', vi.fn().mockReturnValue(new Promise(() => {})))
    start()
    emit('k:b1', NEW)
    emit('k:b1', OLD)
    expect(marks.value.get('k:b1')).toBe(NEW)
  })

  it('keeps an optimistic mark over an older fetched value', async () => {
    let resolveGet!: (v: unknown) => void
    const fetchMock = vi.fn()
      .mockReturnValueOnce(new Promise((r) => { resolveGet = r }))
      .mockResolvedValue({ ok: true })
    vi.stubGlobal('fetch', fetchMock)
    start()
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    await markSeen('failed:c1', NEW)
    resolveGet({
      ok: true,
      json: () => Promise.resolve({ baseline: T, marks: [{ key: 'failed:c1', seenThrough: OLD }] }),
    })
    await vi.waitFor(() => expect(marks.value.get('failed:c1')).toBe(NEW))
    await new Promise(r => setTimeout(r, 0))
    expect(marks.value.get('failed:c1')).toBe(NEW)
  })

  it('sends one PUT for the same since twice', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true })
    vi.stubGlobal('fetch', fetchMock)
    await markSeen('finished:d1', T)
    await markSeen('finished:d1', T)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

describe('markOutcomeSeen', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('marks the outcome key at lastActivity, and does nothing when the agent shows another outcome', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true })
    vi.stubGlobal('fetch', fetchMock)
    const { markOutcomeSeen } = await freshMarks()
    const agent = { sessionId: 's1', status: 'finished', lastActivity: T } as never
    await markOutcomeSeen(agent, 'failed')
    expect(fetchMock).not.toHaveBeenCalled()
    await markOutcomeSeen(agent, 'finished')
    expect(JSON.parse(fetchMock.mock.calls[0]![1].body)).toEqual({ key: 'finished:s1', seenThrough: T })
  })
})

describe('stream', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('applies an attention_marked event and loads the baseline', async () => {
    MockEventSource.instances = []
    vi.stubGlobal('EventSource', MockEventSource)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ baseline: T, marks: [{ key: 'seed:1', seenThrough: T }] }),
    }))
    const { marks, baseline, start } = (await freshMarks()).useAttentionMarks()
    start()
    await vi.waitFor(() => expect(baseline.value).toBe(T))
    expect(marks.value.get('seed:1')).toBe(T)
    MockEventSource.instances.at(-1)!.emit('attention', { type: 'attention_marked', mark: { key: 'k:1', seenThrough: '2026-11-19T11:00:00Z' } })
    expect(marks.value.get('k:1')).toBe('2026-11-19T11:00:00Z')
  })

  it('refetches the marks on every attention_ready frame', async () => {
    MockEventSource.instances = []
    vi.stubGlobal('EventSource', MockEventSource)
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ baseline: T, marks: [] }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const { baseline, start } = (await freshMarks()).useAttentionMarks()
    start()
    await vi.waitFor(() => expect(baseline.value).toBe(T))
    const initial = fetchMock.mock.calls.length
    const stream = MockEventSource.instances.at(-1)!
    stream.emit('attention', { type: 'attention_ready' })
    stream.emit('attention', { type: 'attention_ready' })
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(initial + 2))
  })

  it('assigns the fetched marks in one step', async () => {
    MockEventSource.instances = []
    vi.stubGlobal('EventSource', MockEventSource)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ baseline: T, marks: [1, 2, 3].map(n => ({ key: `k:${n}`, seenThrough: T })) }),
    }))
    const { marks, start } = (await freshMarks()).useAttentionMarks()
    const assigned = vi.fn()
    watch(marks, assigned, { flush: 'sync' })
    start()
    await vi.waitFor(() => expect(marks.value.size).toBe(3))
    expect(assigned).toHaveBeenCalledTimes(1)
  })
})
