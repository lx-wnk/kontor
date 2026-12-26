import type { SseTopic } from './sseConnection'
import { SSE_FALLBACK_POLL_MS } from '../utils/sse'
import { subscribeSse } from './sseConnection'

export interface CreateSseResourceOptions {
  /** Topic on the tab's shared stream. */
  topic: SseTopic
  /** Initial load + poll body, also the catch-up after missed events. Owns its own state/loading/error. */
  fetchInitial: () => void | Promise<void>
  /** Raw SSE `event.data`; caller parses and applies. */
  onMessage: (data: string) => void
  /** Poll cadence while the stream is down. Default {@link SSE_FALLBACK_POLL_MS}. */
  fallbackPollMs?: number
  /** Keep polling while the tab is hidden, for state that shows outside the page (the title count). */
  pollWhenHidden?: boolean
  /** Run an immediate fetch when polling starts (don't wait one interval). */
  pollLeading?: boolean
  /** The server opens every connection with this topic's current state, so an open needs no fetch. */
  snapshotOnConnect?: boolean
  /** Fires on every (re)connect — e.g. drain queued messages. */
  onConnected?: () => void
  /** The server refused or ended the stream; from here on only the poll runs. */
  onDropped?: () => void
}

export interface SseResource {
  startStream: () => void
  stopStream: () => void
}

/**
 * One topic's lifecycle for SSE-first composables: ref-counted subscribers on
 * the shared connection, a fallback poll while it is down, and a refetch when it
 * opens. The caller keeps its own reactive state and supplies `fetchInitial`
 * (load/poll) + `onMessage` (apply a live frame).
 */
export function createSseResource(opts: CreateSseResourceOptions): SseResource {
  const {
    topic,
    fetchInitial,
    onMessage,
    fallbackPollMs = SSE_FALLBACK_POLL_MS,
    pollWhenHidden = false,
    pollLeading = false,
    snapshotOnConnect = false,
    onConnected,
    onDropped,
  } = opts

  let pollTimer: ReturnType<typeof setInterval> | null = null
  let subscriberCount = 0
  let unsubscribe: (() => void) | null = null
  let fetching = false
  let fetchAgain = false
  let arrived: string[] = []

  // The answer to a query can be older than an event that arrives while it runs:
  // queries go one after another, and such events are applied again on top.
  async function sync(): Promise<void> {
    fetchAgain = fetching
    if (fetching)
      return
    fetching = true
    try {
      do {
        fetchAgain = false
        arrived = []
        await fetchInitial()
      } while (fetchAgain)
    }
    finally {
      fetching = false
      arrived.forEach(onMessage)
    }
  }

  function startPolling(): void {
    if (pollTimer)
      return
    if (pollLeading)
      void sync()
    pollTimer = setInterval(() => {
      void sync()
    }, fallbackPollMs)
  }

  function stopPolling(): void {
    if (pollTimer) {
      clearInterval(pollTimer)
      pollTimer = null
    }
  }

  function startStream(): void {
    subscriberCount++
    if (subscriberCount > 1)
      return
    void sync()
    unsubscribe = subscribeSse({
      topic,
      onMessage(data) {
        if (fetching)
          arrived.push(data)
        onMessage(data)
      },
      onUp(missed) {
        stopPolling()
        if (missed && !snapshotOnConnect)
          void sync()
        onConnected?.()
      },
      onDown(reason) {
        if (reason === 'hidden' && !pollWhenHidden)
          stopPolling()
        else
          startPolling()
        if (reason === 'dropped')
          onDropped?.()
      },
    })
  }

  function stopStream(): void {
    if (subscriberCount === 0)
      return
    subscriberCount--
    if (subscriberCount > 0)
      return
    unsubscribe?.()
    unsubscribe = null
    stopPolling()
  }

  return { startStream, stopStream }
}
