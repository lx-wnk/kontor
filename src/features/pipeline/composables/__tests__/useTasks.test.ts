import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, nextTick } from 'vue'
import { MockEventSource } from '@/test/mockEventSource'

// Provide a minimal localStorage stub (the composable reads/writes to it at module load).
const store: Record<string, string> = {}
globalThis.localStorage = {
  getItem: (k: string) => store[k] ?? null,
  setItem: (k: string, v: string) => { store[k] = v },
  removeItem: (k: string) => { delete store[k] },
  clear: () => { Object.keys(store).forEach(k => delete store[k]) },
  length: 0,
  key: () => null,
}

let useTasks: typeof import('@/features/pipeline/composables/useTasks').useTasks

beforeEach(async () => {
  globalThis.localStorage.clear()
  MockEventSource.instances = []
  vi.stubGlobal('EventSource', MockEventSource)
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
    ok: true,
    json: () => Promise.resolve([]),
  }))
  vi.resetModules()
  const mod = await import('@/features/pipeline/composables/useTasks')
  useTasks = mod.useTasks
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

describe('useTasks', () => {
  // A caller passing autoStart: false never increments the shared subscriber
  // count, so it must not decrement it on unmount either — only a caller that
  // started the stream may stop it. PipelinePanel mounts and unmounts on every
  // cockpit<->other-view switch, and the cockpit is the landing view; without
  // this, one switch away closes the tasks stream for every other consumer,
  // App.vue included, and live task updates stop app-wide with no error shown.
  it('a caller opted out of owning the stream (autoStart: false) does not tear it down for an owner on repeated mount/unmount', async () => {
    const owner = withSetup(() => useTasks({ autoStart: true }))
    await nextTick()
    expect(MockEventSource.instances).toHaveLength(1)
    const es = MockEventSource.instances[0]
    expect(es.readyState).not.toBe(2)

    withSetup(() => useTasks({ autoStart: false })).wrapper.unmount()
    withSetup(() => useTasks({ autoStart: false })).wrapper.unmount()

    expect(es.readyState).not.toBe(2)
    owner.wrapper.unmount()
  })

  // Events are lost while a tab is hidden or the server restarts; the list omits metadata.
  // With a login, the list also omits tasks the user does not own (MCP-created ones).
  it('after a reconnect reloads the open task in full, and closes it only when the server says it is gone', async () => {
    const full = { id: 't1', title: 'new title', metadata: '{"spec":"s"}' }
    let list = [{ id: 't1', title: 'new title' }]
    let status = 200
    vi.stubGlobal('fetch', vi.fn(async (url: string) => url === '/api/tasks/t1'
      ? { ok: status === 200, status, json: async () => full }
      : { ok: true, status: 200, json: async () => list }))
    const { result, wrapper } = withSetup(() => useTasks())
    await flushPromises()
    result.selectTask({ id: 't1', title: 'old title' } as any)

    const es = MockEventSource.instances[0]
    const reconnect = async () => {
      es.fail(MockEventSource.CONNECTING)
      es.connect()
      await flushPromises()
    }
    await reconnect()
    expect(result.selectedTask.value).toEqual(full)

    list = []
    await reconnect()
    expect(result.selectedTask.value).toEqual(full)

    status = 500
    await reconnect()
    expect(result.selectedTask.value).toEqual(full)

    status = 404
    await reconnect()
    expect(result.selectedTask.value).toBeNull()
    expect(result.tasks.value).toEqual([])
    wrapper.unmount()
  })

  // Hidden tab: request A is answered and B asked, so the task awaits a decision before and after.
  it('after a request event and after missed events, needs-you and the open task show what is pending now', async () => {
    const { usePendingPermissions } = await import('@/composables/usePendingPermissions')
    const { useTaskDetails } = await import('@/features/pipeline/composables/useTaskDetails')
    const task = { id: 't1', title: 'T', cwd: '/repo', currentStage: 'implementation', hasPendingPermissions: true }
    let pending = 'A'
    vi.stubGlobal('fetch', vi.fn(async (url: string) => ({
      ok: true,
      status: 200,
      json: async () => {
        if (url === '/api/tasks/t1')
          return task
        if (url === '/api/tasks/t1/permission-requests')
          return [{ id: pending, stageRunId: 'r1', outcome: null }]
        return url.startsWith('/api/tasks?') ? [task] : []
      },
    })))
    const { result, wrapper } = withSetup(() => {
      const { tasks, selectedTask, selectTask } = useTasks()
      selectTask(task as any)
      return { queue: usePendingPermissions(tasks), modal: useTaskDetails(selectedTask) }
    })
    const shown = () => ({
      queue: result.queue.items.value.flatMap(i => i.requests.map(r => r.id)),
      modal: result.modal.pendingRequests.value.map(r => r.id),
    })
    const es = MockEventSource.instances[0]
    es.connect()
    await flushPromises()
    expect(shown()).toEqual({ queue: ['A'], modal: ['A'] })

    // Connected: the event of a request leaves the set of waiting tasks as it was.
    pending = 'A2'
    es.emit('tasks', { type: 'permission_request', taskId: 't1', payload: task })
    await flushPromises()
    expect(shown()).toEqual({ queue: ['A2'], modal: ['A2'] })

    pending = 'B'
    es.fail(MockEventSource.CONNECTING)
    es.connect()
    await flushPromises()
    expect(shown()).toEqual({ queue: ['B'], modal: ['B'] })
    wrapper.unmount()
  })

  it('initialises with empty task list', () => {
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    expect(result.tasks).toBeDefined()
    expect(Array.isArray(result.tasks.value)).toBe(true)
    wrapper.unmount()
  })

  it('exposes a loading ref that starts as true', () => {
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    expect(result.isLoading.value).toBe(true)
    wrapper.unmount()
  })

  it('exposes selectTask function that updates selectedTask', () => {
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    expect(typeof result.selectTask).toBe('function')
    // Set a non-null task first, then clear it to verify null assignment works.
    // Note: Vue wraps objects in a Proxy, so use toStrictEqual rather than toBe.
    const fakeTask = { id: 'test-id' } as any
    result.selectTask(fakeTask)
    expect(result.selectedTask.value).toStrictEqual(fakeTask)
    result.selectTask(null)
    expect(result.selectedTask.value).toBeNull()
    wrapper.unmount()
  })

  it('exposes tasksByStage function', () => {
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    expect(typeof result.tasksByStage).toBe('function')
    wrapper.unmount()
  })

  it('refetch requests all task kinds so routine jobs reach the needs-you band', async () => {
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: () => Promise.resolve([]) })
    vi.stubGlobal('fetch', fetchMock)
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))

    await result.refetch()

    expect(fetchMock.mock.calls[0][0]).toBe('/api/tasks?kind=all')
    wrapper.unmount()
  })

  it('excludes routine jobs from stage groupings while keeping them in the raw task list', () => {
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    result.tasks.value = [
      { id: 'p1', kind: 'pipeline', currentStage: 'implementation', rank: 100, createdAt: '2026-01-01T00:00:00Z' },
      { id: 'j1', kind: 'job', currentStage: 'job', needsUser: true, rank: 200, createdAt: '2026-01-01T00:00:00Z' },
    ] as any

    expect(result.tasks.value).toHaveLength(2)
    expect((result.tasksByStageMap.value as Record<string, unknown>).job).toBeUndefined()
    expect(result.tasksByStage('implementation').map(t => t.id)).toEqual(['p1'])
    wrapper.unmount()
  })

  it('tasksByStageMap orders each stage by rank ascending', () => {
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    result.tasks.value = [
      { id: 'c', currentStage: 'ready', rank: 300, createdAt: '2026-01-01T00:00:00Z' },
      { id: 'a', currentStage: 'ready', rank: 100, createdAt: '2026-01-01T00:00:00Z' },
      { id: 'b', currentStage: 'ready', rank: 200, createdAt: '2026-01-01T00:00:00Z' },
    ] as any
    expect(result.tasksByStageMap.value.ready!.map(t => t.id)).toEqual(['a', 'b', 'c'])
    wrapper.unmount()
  })

  it('falls back to createdAt when rank is absent', () => {
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    result.tasks.value = [
      { id: 'new', currentStage: 'ready', createdAt: '2026-02-01T00:00:00Z' },
      { id: 'old', currentStage: 'ready', createdAt: '2026-01-01T00:00:00Z' },
    ] as any
    expect(result.tasksByStageMap.value.ready!.map(t => t.id)).toEqual(['old', 'new'])
    wrapper.unmount()
  })

  it('reorderTask sets the midpoint rank optimistically, then reconciles with the server value', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    result.tasks.value = [
      { id: 'a', currentStage: 'ready', rank: 1000, createdAt: '2026-01-01T00:00:00Z' },
      { id: 'm', currentStage: 'ready', rank: 5000, createdAt: '2026-01-01T00:00:00Z' },
      { id: 'b', currentStage: 'ready', rank: 3000, createdAt: '2026-01-01T00:00:00Z' },
    ] as any
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ id: 'm', rank: 2222 }),
    }))

    const pending = mod.reorderTask('m', 'a', 'b')
    // Synchronous optimistic update: midpoint of 1000 and 3000.
    expect(result.tasks.value.find(t => t.id === 'm')!.rank).toBe(2000)
    await pending
    // Reconciled with the server-authoritative rank.
    expect(result.tasks.value.find(t => t.id === 'm')!.rank).toBe(2222)
    wrapper.unmount()
  })

  it('reorderTask rolls back the rank when the server rejects', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    const { result, wrapper } = withSetup(() => useTasks({ autoStart: false }))
    result.tasks.value = [
      { id: 'a', currentStage: 'ready', rank: 1000, createdAt: '2026-01-01T00:00:00Z' },
      { id: 'm', currentStage: 'ready', rank: 5000, createdAt: '2026-01-01T00:00:00Z' },
      { id: 'b', currentStage: 'ready', rank: 3000, createdAt: '2026-01-01T00:00:00Z' },
    ] as any
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false,
      json: () => Promise.resolve({ error: 'boom' }),
    }))

    await expect(mod.reorderTask('m', 'a', 'b')).rejects.toThrow('boom')
    expect(result.tasks.value.find(t => t.id === 'm')!.rank).toBe(5000)
    wrapper.unmount()
  })

  it('resolvePermissionRequest posts to the task-scoped route with the decision', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: () => Promise.resolve({}) })
    vi.stubGlobal('fetch', fetchMock)

    await mod.resolvePermissionRequest('T1', 'R1', 'deny_once')

    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/tasks/T1/permission-requests/R1/resolve')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({ decision: 'deny_once' })
  })

  it('bulkResolvePermissionRequests sends the decision and permissionIds', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: () => Promise.resolve({ resolved: 2, errors: [] }) })
    vi.stubGlobal('fetch', fetchMock)

    await mod.bulkResolvePermissionRequests('T1', ['R1', 'R2'], 'allow_routine')

    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/permission-requests/bulk-resolve')
    expect(init.method).toBe('POST')
    expect(JSON.parse(init.body)).toEqual({ taskId: 'T1', decision: 'allow_routine', permissionIds: ['R1', 'R2'], remember: false })
  })

  it('bulkResolvePermissionRequests sends a deny_once decision', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: () => Promise.resolve({ resolved: 1, errors: [] }) })
    vi.stubGlobal('fetch', fetchMock)

    await mod.bulkResolvePermissionRequests('T1', ['R1'], 'deny_once')

    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ taskId: 'T1', decision: 'deny_once', permissionIds: ['R1'], remember: false })
  })

  it('bulkResolvePermissionRequests sends remember: true when opted in', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    const fetchMock = vi.fn().mockResolvedValue({ ok: true, json: () => Promise.resolve({ resolved: 1, errors: [] }) })
    vi.stubGlobal('fetch', fetchMock)

    await mod.bulkResolvePermissionRequests('T1', ['R1'], 'allow_once', true)

    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ taskId: 'T1', decision: 'allow_once', permissionIds: ['R1'], remember: true })
  })

  it('bulkResolvePermissionRequests returns the resolved/errors payload', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: true,
      json: () => Promise.resolve({ resolved: 1, errors: ['permission R2 not pending for task T1'] }),
    }))

    const res = await mod.bulkResolvePermissionRequests('T1', ['R1', 'R2'], 'allow_once')

    expect(res).toEqual({ resolved: 1, errors: ['permission R2 not pending for task T1'] })
  })

  it('resolvePermissionRequest throws the server error on a non-ok response', async () => {
    const mod = await import('@/features/pipeline/composables/useTasks')
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue({
      ok: false,
      json: () => Promise.resolve({ error: 'not found' }),
    }))

    await expect(mod.resolvePermissionRequest('T1', 'R1', 'allow_once')).rejects.toThrow('not found')
  })
})
