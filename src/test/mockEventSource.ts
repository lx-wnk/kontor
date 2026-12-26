/** Test double for the shared stream: records every connection and lets a test drive it. */
export class MockEventSource {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2
  static instances: MockEventSource[] = []

  static get open(): MockEventSource[] {
    return MockEventSource.instances.filter(es => es.readyState !== MockEventSource.CLOSED)
  }

  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  readyState: number = MockEventSource.CONNECTING
  private listeners = new Map<string, ((e: MessageEvent) => void)[]>()

  constructor(public url: string) {
    MockEventSource.instances.push(this)
  }

  addEventListener(topic: string, fn: (e: MessageEvent) => void): void {
    this.listeners.set(topic, [...this.listeners.get(topic) ?? [], fn])
  }

  connect(): void {
    this.readyState = MockEventSource.OPEN
    this.onopen?.()
  }

  emit(topic: string, event: unknown): void {
    for (const fn of this.listeners.get(topic) ?? [])
      fn({ data: JSON.stringify(event) } as MessageEvent)
  }

  /** CONNECTING is a transient drop the browser repairs, CLOSED a permanent one. */
  fail(readyState: number): void {
    this.readyState = readyState
    this.onerror?.()
  }

  close(): void {
    this.readyState = MockEventSource.CLOSED
  }
}
