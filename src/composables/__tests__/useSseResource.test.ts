import type { SseResource } from '../useSseResource'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { MockEventSource } from '@/test/mockEventSource'
import { SSE_FALLBACK_POLL_MS, SSE_RETRY_DELAY_MS } from '../../utils/sse'
import { createSseResource } from '../useSseResource'

const lastSource = () => MockEventSource.instances.at(-1)!

let started: SseResource[] = []

/** Creates and starts a resource; the module-level connection is shared, so every one is stopped after the test. */
function start(options: Partial<Parameters<typeof createSseResource>[0]> = {}) {
  const fetchInitial = vi.fn()
  const onMessage = vi.fn()
  const res = createSseResource({ topic: 'tasks', fetchInitial, onMessage, ...options })
  res.startStream()
  started.push(res)
  return { res, fetchInitial, onMessage }
}

function setHidden(hidden: boolean) {
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
  document.dispatchEvent(new Event('visibilitychange'))
}

beforeEach(() => {
  MockEventSource.instances = []
  vi.stubGlobal('EventSource', MockEventSource)
  vi.useFakeTimers()
})

afterEach(() => {
  started.forEach(res => res.stopStream())
  started = []
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('createSseResource', () => {
  it('shares one connection between topics and delivers each frame to its own topic only', () => {
    const tasks = start({ topic: 'tasks' })
    const schedules = start({ topic: 'tasks' })
    const agents = start({ topic: 'agents' })

    expect(MockEventSource.instances).toHaveLength(1)
    expect(lastSource().url).toBe('/api/stream')

    lastSource().emit('tasks', { a: 1 })
    expect(tasks.onMessage).toHaveBeenCalledExactlyOnceWith('{"a":1}')
    expect(schedules.onMessage).toHaveBeenCalledExactlyOnceWith('{"a":1}')
    expect(agents.onMessage).not.toHaveBeenCalled()
  })

  it('keeps the connection until the last topic stops, and delivers nothing to a stopped one', () => {
    const tasks = start({ topic: 'tasks' })
    const agents = start({ topic: 'agents' })

    tasks.res.stopStream()
    lastSource().emit('tasks', {})
    expect(tasks.onMessage).not.toHaveBeenCalled()
    expect(MockEventSource.open).toHaveLength(1)

    agents.res.stopStream()
    expect(MockEventSource.open).toHaveLength(0)
  })

  it('ref-counts the subscribers of one resource', () => {
    const { res, fetchInitial } = start()
    res.startStream()
    expect(fetchInitial).toHaveBeenCalledTimes(1)

    res.stopStream()
    expect(MockEventSource.open).toHaveLength(1)
    res.stopStream()
    expect(MockEventSource.open).toHaveLength(0)
  })

  it('opens a new connection after everything stopped, without counting it as a reconnect', () => {
    start().res.stopStream()
    const { fetchInitial } = start()
    expect(MockEventSource.open).toHaveLength(1)

    lastSource().connect()
    expect(fetchInitial).toHaveBeenCalledTimes(1)
  })

  it('fires onConnected on every connect, and at once for a topic that joins an open connection', () => {
    const first = vi.fn()
    start({ onConnected: first })
    expect(first).not.toHaveBeenCalled()
    lastSource().connect()
    expect(first).toHaveBeenCalledTimes(1)

    const late = vi.fn()
    start({ topic: 'agents', onConnected: late })
    expect(late).toHaveBeenCalledTimes(1)
    expect(MockEventSource.instances).toHaveLength(1)
  })

  it('leaves a transient error to the browser and refetches when the connection is back', () => {
    const tasks = start()
    const agents = start({ topic: 'agents', snapshotOnConnect: true })
    lastSource().connect()
    expect(tasks.fetchInitial).toHaveBeenCalledTimes(1)

    lastSource().fail(MockEventSource.CONNECTING)
    vi.advanceTimersByTime(SSE_FALLBACK_POLL_MS)
    expect(tasks.fetchInitial).toHaveBeenCalledTimes(1) // no polling started
    expect(MockEventSource.instances).toHaveLength(1)

    lastSource().connect()
    expect(tasks.fetchInitial).toHaveBeenCalledTimes(2)
    expect(agents.fetchInitial).toHaveBeenCalledTimes(1) // the server sends its snapshot
  })

  it('polls after a permanent drop until a retry connects, then refetches once', () => {
    const { fetchInitial } = start({ fallbackPollMs: SSE_RETRY_DELAY_MS - 1 })
    lastSource().fail(MockEventSource.CLOSED)
    expect(fetchInitial).toHaveBeenCalledTimes(1)

    vi.advanceTimersByTime(SSE_RETRY_DELAY_MS)
    expect(fetchInitial).toHaveBeenCalledTimes(2)
    expect(MockEventSource.instances).toHaveLength(2)

    lastSource().connect()
    expect(fetchInitial).toHaveBeenCalledTimes(3)
    vi.advanceTimersByTime(SSE_FALLBACK_POLL_MS)
    expect(fetchInitial).toHaveBeenCalledTimes(3)
  })

  it('a cadence longer than the retry delay still polls while every retry fails', () => {
    const { fetchInitial } = start()
    lastSource().fail(MockEventSource.CLOSED)
    vi.advanceTimersByTime(SSE_RETRY_DELAY_MS)
    lastSource().fail(MockEventSource.CLOSED)
    vi.advanceTimersByTime(SSE_RETRY_DELAY_MS)
    expect(fetchInitial).toHaveBeenCalledTimes(2)
  })

  it('a topic that starts during the outage polls instead of opening a second connection', () => {
    start()
    lastSource().fail(MockEventSource.CLOSED)

    const late = start({ topic: 'agents', pollLeading: true })
    expect(late.fetchInitial).toHaveBeenCalledTimes(2) // initial + leading poll
    expect(MockEventSource.open).toHaveLength(0)
  })

  it('releases the connection while the tab is hidden and catches up when it is shown', () => {
    const tasks = start()
    const agents = start({ topic: 'agents', snapshotOnConnect: true })
    lastSource().connect()

    setHidden(true)
    expect(MockEventSource.open).toHaveLength(0)
    vi.advanceTimersByTime(10 * SSE_FALLBACK_POLL_MS)
    expect(tasks.fetchInitial).toHaveBeenCalledTimes(1)

    setHidden(false)
    expect(MockEventSource.open).toHaveLength(1)
    lastSource().connect()
    expect(tasks.fetchInitial).toHaveBeenCalledTimes(2)
    expect(agents.fetchInitial).toHaveBeenCalledTimes(1)
  })

  it('keeps polling a pollWhenHidden topic while hidden and stops once connected', () => {
    const { fetchInitial } = start({ pollWhenHidden: true })
    lastSource().connect()

    setHidden(true)
    vi.advanceTimersByTime(2 * SSE_FALLBACK_POLL_MS)
    expect(fetchInitial).toHaveBeenCalledTimes(3)

    setHidden(false)
    lastSource().connect()
    expect(fetchInitial).toHaveBeenCalledTimes(4)
    vi.advanceTimersByTime(2 * SSE_FALLBACK_POLL_MS)
    expect(fetchInitial).toHaveBeenCalledTimes(4)
  })

  it('a tab opened in the background holds no connection until it is shown', () => {
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    const { fetchInitial } = start()
    expect(MockEventSource.instances).toHaveLength(0)

    setHidden(false)
    expect(MockEventSource.open).toHaveLength(1)
    lastSource().connect()
    expect(fetchInitial).toHaveBeenCalledTimes(2)
  })

  it('hiding the tab during an outage cancels the retry', () => {
    start()
    lastSource().fail(MockEventSource.CLOSED)
    setHidden(true)
    vi.advanceTimersByTime(2 * SSE_RETRY_DELAY_MS)
    expect(MockEventSource.open).toHaveLength(0)
  })
})
