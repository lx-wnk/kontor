import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick } from 'vue'
import { MockEventSource } from '@/test/mockEventSource'

// Provide a minimal localStorage stub.
const store: Record<string, string> = {}
globalThis.localStorage = {
  getItem: (k: string) => store[k] ?? null,
  setItem: (k: string, v: string) => { store[k] = v },
  removeItem: (k: string) => { delete store[k] },
  clear: () => { Object.keys(store).forEach(k => delete store[k]) },
  length: 0,
  key: () => null,
}

let useAgents: typeof import('../useAgents')

beforeEach(async () => {
  MockEventSource.instances = []
  vi.stubGlobal('EventSource', MockEventSource)
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
    ok: true,
    json: () => Promise.resolve([]),
  }))
  vi.resetModules()
  useAgents = await import('../useAgents')
})

afterEach(() => {
  vi.unstubAllGlobals()
})

/**
 * Helper: mount a wrapper component to provide the Vue lifecycle context
 * that composables using onUnmounted require.
 */
function withSetup<T>(composable: () => T) {
  let result!: T
  const Wrapper = defineComponent({
    setup() {
      result = composable()
      return {}
    },
    template: '<div />',
  })
  const wrapper = mount(Wrapper, { attachTo: document.body })
  return { result, wrapper }
}

describe('useAgents', () => {
  it('initialises with an agents ref', async () => {
    const { result, wrapper } = withSetup(() => useAgents.useAgents({ autoStart: false }))
    expect(result.agents).toBeDefined()
    expect(Array.isArray(result.agents.value)).toBe(true)
    wrapper.unmount()
  })

  it('exposes filteredAgents and searchQuery refs', async () => {
    const { result, wrapper } = withSetup(() => useAgents.useAgents({ autoStart: false }))
    expect(result.filteredAgents).toBeDefined()
    expect(result.searchQuery).toBeDefined()
    wrapper.unmount()
  })

  it('creates an EventSource connection when autoStart is true', async () => {
    const { wrapper } = withSetup(() => useAgents.useAgents({ autoStart: true }))
    await nextTick()
    // SSE connection must be established after the first tick.
    expect(MockEventSource.instances.length).toBeGreaterThan(0)
    wrapper.unmount()
  })

  it('selectAgent updates selectedAgent', async () => {
    const { result, wrapper } = withSetup(() => useAgents.useAgents({ autoStart: false }))
    // Set a non-null value first, then clear it to verify null assignment works.
    // Note: Vue wraps objects in a Proxy, so use toStrictEqual rather than toBe.
    const fakeAgent = { sessionId: 'test' } as any
    result.selectAgent(fakeAgent)
    expect(result.selectedAgent.value).toStrictEqual(fakeAgent)
    result.selectAgent(null)
    expect(result.selectedAgent.value).toBeNull()
    wrapper.unmount()
  })

  // A caller passing autoStart: false never increments the shared subscriber
  // count, so it must not decrement it on unmount either — only a caller that
  // started the stream may stop it. DashboardView mounts/unmounts on every
  // dashboard<->other-view switch; without this, two switches away from
  // Dashboard silently close the stream for every other consumer (e.g. App.vue).
  it('a caller opted out of owning the stream (autoStart: false) does not tear it down for an owner on repeated mount/unmount', async () => {
    const owner = withSetup(() => useAgents.useAgents({ autoStart: true }))
    await nextTick()
    expect(MockEventSource.instances).toHaveLength(1)
    const es = MockEventSource.instances[0]
    expect(es.readyState).not.toBe(2)

    withSetup(() => useAgents.useAgents({ autoStart: false })).wrapper.unmount()
    withSetup(() => useAgents.useAgents({ autoStart: false })).wrapper.unmount()

    expect(es.readyState).not.toBe(2)
    owner.wrapper.unmount()
  })
})

describe('useAgents costTrend', () => {
  it('keeps the last known cost of an agent that switches to a model without a price', async () => {
    const { result, wrapper } = withSetup(() => useAgents.useAgents({ autoStart: true }))
    await flushPromises()
    const es = MockEventSource.instances[0]
    const frame = (...agents: object[]) => es.emit('agents', { agents: agents.map(a => ({ tokenUsage: {}, ...a })) })
    frame({ sessionId: 'a', costEstimate: 5 }, { sessionId: 'b', costEstimate: 1 })
    frame({ sessionId: 'a', costEstimate: 0, costUnknown: true }, { sessionId: 'b', costEstimate: 2 })
    frame({ sessionId: 'a', costEstimate: 0, costUnknown: true }, { sessionId: 'b', costEstimate: 2 })
    expect(result.costTrend.value.slice(-3).map(p => p.cost)).toEqual([6, 7, 7])
    wrapper.unmount()
  })
})

describe('useAgents pendingCapabilityDecisions', () => {
  it('a poll response (no decisions field) leaves the pending list untouched', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve([]),
    }))
    const { result, wrapper } = withSetup(() => useAgents.useAgents({ autoStart: false }))
    result.pendingCapabilityDecisions.value = [{ id: 'cap-1' } as any]

    result.startStream()
    await flushPromises()

    expect(result.pendingCapabilityDecisions.value).toEqual([{ id: 'cap-1' }])
    wrapper.unmount()
  })

  it('an SSE frame replaces the pending list, except the opening scan, which has no such field', async () => {
    const { result, wrapper } = withSetup(() => useAgents.useAgents({ autoStart: true }))
    await flushPromises()
    result.pendingCapabilityDecisions.value = [{ id: 'cap-1' } as any]

    const es = MockEventSource.instances[0]
    es.emit('agents', { agents: [], trend: [] })
    expect(result.pendingCapabilityDecisions.value).toEqual([{ id: 'cap-1' }])

    es.emit('agents', { agents: [], trend: [], pendingCapabilityDecisions: [] })
    expect(result.pendingCapabilityDecisions.value).toEqual([])
    wrapper.unmount()
  })
})

// Needs-you may claim "all clear" only while this is 'ready'.
describe('useAgents decisionsState', () => {
  const FRAME = { agents: [], trend: [], pendingCapabilityDecisions: [] }

  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  async function startAgents() {
    const { result, wrapper } = withSetup(() => useAgents.useAgents({ autoStart: true }))
    await flushPromises()
    return { result, wrapper, es: MockEventSource.instances[0] }
  }

  it('waits for a frame that carries decisions; neither the list request nor the opening scan does', async () => {
    const { result, wrapper, es } = await startAgents()
    expect(result.isLoading.value).toBe(false)
    expect(result.decisionsState.value).toBe('loading')

    es.connect()
    es.emit('agents', { agents: [], trend: [] })
    expect(result.decisionsState.value).toBe('loading')

    es.emit('agents', FRAME)
    expect(result.decisionsState.value).toBe('ready')
    await vi.advanceTimersByTimeAsync(60_000)
    expect(result.decisionsState.value).toBe('ready')
    wrapper.unmount()
  })

  it('fails instead of loading forever when the stream never delivers, and recovers with a frame', async () => {
    const { result, wrapper, es } = await startAgents()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(result.decisionsState.value).toBe('failed')

    es.connect()
    es.emit('agents', FRAME)
    expect(result.decisionsState.value).toBe('ready')
    wrapper.unmount()
  })

  it('fails while the stream is refused and only the poll runs, also after earlier frames', async () => {
    const { result, wrapper, es } = await startAgents()
    es.connect()
    es.emit('agents', FRAME)
    es.fail(MockEventSource.CLOSED)
    await flushPromises()
    expect(result.error.value).toBeNull()
    expect(result.decisionsState.value).toBe('failed')
    wrapper.unmount()
  })

  it('releasing the stream in a hidden tab is no failure', async () => {
    const { result, wrapper, es } = await startAgents()
    es.connect()
    es.emit('agents', FRAME)
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    document.dispatchEvent(new Event('visibilitychange'))
    expect(result.decisionsState.value).toBe('ready')
    wrapper.unmount()
    hidden.mockRestore()
  })
})
