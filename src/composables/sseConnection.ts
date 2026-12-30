import { SSE_RETRY_DELAY_MS } from '../utils/sse'

// Event names on GET /api/stream. Hand-kept parity with the Topic constants in
// server/internal/sse/fanin.go.
export const SSE_TOPICS = ['agents', 'attention', 'tasks', 'projects', 'spawners', 'cloud-sessions', 'plan-usage', 'settings'] as const
export type SseTopic = typeof SSE_TOPICS[number]

export interface SseSubscriber {
  topic: SseTopic
  /** Raw SSE `event.data`; the subscriber parses and applies. */
  onMessage: (data: string) => void
  /** The connection is open. `missed`: events may have been lost before it was, so query again. */
  onUp?: (missed: boolean) => void
  /** No connection: refused by the server (retried after a delay), or released because the tab is hidden. */
  onDown?: (reason: 'dropped' | 'hidden') => void
}

/**
 * The tab's one permanent connection, shared by every topic. Browsers allow six
 * HTTP/1.1 connections per host across all tabs; one stream per topic used them
 * up and left every other request of the page waiting. For the same reason a
 * hidden tab holds none and catches up when it is shown again.
 */
const subscribers = new Set<SseSubscriber>()
let source: EventSource | null = null
let retryTimer: ReturnType<typeof setTimeout> | null = null

function connect(): void {
  retryTimer = null
  source = new EventSource('/api/stream')
  for (const topic of SSE_TOPICS) {
    source.addEventListener(topic, (e) => {
      for (const s of subscribers) {
        if (s.topic === topic)
          s.onMessage(e.data)
      }
    })
  }
  source.onopen = () => {
    for (const s of subscribers)
      s.onUp?.(true)
  }
  source.onerror = () => {
    // Any other state is a transient error; the EventSource reconnects by itself.
    if (source?.readyState !== EventSource.CLOSED)
      return
    disconnect()
    retryTimer = setTimeout(connect, SSE_RETRY_DELAY_MS)
    for (const s of subscribers)
      s.onDown?.('dropped')
  }
}

function disconnect(): void {
  source?.close()
  source = null
  if (retryTimer)
    clearTimeout(retryTimer)
  retryTimer = null
}

function handleVisibilityChange(): void {
  disconnect()
  if (!document.hidden) {
    connect()
    return
  }
  for (const s of subscribers)
    s.onDown?.('hidden')
}

/** Tries again now instead of after the retry delay. An open connection, and a hidden tab, stay as they are. */
export function reconnectSse(): void {
  if (subscribers.size === 0 || document.hidden || source?.readyState === EventSource.OPEN)
    return
  disconnect()
  connect()
}

/** Adds a subscriber, opening the connection for the first one. Returns the unsubscribe function. */
export function subscribeSse(subscriber: SseSubscriber): () => void {
  if (subscribers.size === 0)
    document.addEventListener('visibilitychange', handleVisibilityChange)
  subscribers.add(subscriber)

  if (document.hidden)
    subscriber.onDown?.('hidden')
  else if (retryTimer)
    subscriber.onDown?.('dropped')
  else if (!source)
    connect()
  else if (source.readyState === EventSource.OPEN)
    subscriber.onUp?.(false)

  return () => {
    if (!subscribers.delete(subscriber) || subscribers.size > 0)
      return
    document.removeEventListener('visibilitychange', handleVisibilityChange)
    disconnect()
  }
}
