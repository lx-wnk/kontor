import type { PipelineTask } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { useTaskPullRequest } from '@/features/pipeline/composables/useTaskPullRequest'

const fetchMock = vi.fn()
const answer = (state: string) => fetchMock.mockImplementation(async () => Response.json({ number: 7, url: 'https://x', state: 'open', headSha: 'a', checks: { state, failed: [], total: 2 } }))

function setHidden(hidden: boolean): void {
  Object.defineProperty(document, 'hidden', { configurable: true, value: hidden })
  document.dispatchEvent(new Event('visibilitychange'))
}

function start(over: Partial<PipelineTask> = {}) {
  let api!: ReturnType<typeof useTaskPullRequest>
  const task = ref({ id: 't1', currentStage: 'done', draftPrUrl: 'https://x', ...over } as PipelineTask)
  const wrapper = mount({ setup: () => {
    api = useTaskPullRequest(task)
    return () => null
  } })
  return { api, task, wrapper }
}

describe('useTaskPullRequest', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    setHidden(false)
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('reads every 30 seconds while checks run, and stops when they are done', async () => {
    answer('pending')
    const { api, wrapper } = start()
    await flushPromises()
    expect(fetchMock).toHaveBeenCalledTimes(1)

    await vi.advanceTimersByTimeAsync(30_000)
    expect(fetchMock).toHaveBeenCalledTimes(2)

    answer('success')
    await vi.advanceTimersByTimeAsync(30_000)
    expect(api.pullRequest.value?.checks.state).toBe('success')
    await vi.advanceTimersByTimeAsync(300_000)
    expect(fetchMock).toHaveBeenCalledTimes(3)
    wrapper.unmount()
  })

  it('waits three minutes for the checks of a push, and not for another task', async () => {
    answer('none')
    const { api, task, wrapper } = start()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(fetchMock).toHaveBeenCalledTimes(1)

    await api.awaitChecks('t1', 'a')
    await vi.advanceTimersByTimeAsync(600_000)
    expect(fetchMock).toHaveBeenCalledTimes(2 + 6)

    await api.awaitChecks('t1', 'a')
    task.value = { ...task.value, id: 't2' }
    await flushPromises()
    const before = fetchMock.mock.calls.length
    await api.awaitChecks('t1', 'a')
    await vi.advanceTimersByTimeAsync(180_000)
    expect(fetchMock).toHaveBeenCalledTimes(before)
    wrapper.unmount()
  })

  it('does not read while the page is hidden', async () => {
    answer('pending')
    const { wrapper } = start()
    await flushPromises()
    setHidden(true)
    await vi.advanceTimersByTimeAsync(300_000)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    setHidden(false)
    await flushPromises()
    expect(fetchMock).toHaveBeenCalledTimes(2)
    wrapper.unmount()
  })

  it('asks nothing for a task without a pull request, or one still running', async () => {
    answer('pending')
    start({ draftPrUrl: null }).wrapper.unmount()
    start({ currentStage: 'implementation' }).wrapper.unmount()
    await flushPromises()
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('keeps what it knew when a later read fails', async () => {
    answer('pending')
    const { api, wrapper } = start()
    await flushPromises()
    fetchMock.mockImplementation(async () => Response.json({ error: 'gh: not logged in' }, { status: 502 }))
    await vi.advanceTimersByTimeAsync(30_000)
    expect(api.error.value).toBe('gh: not logged in')
    expect(api.pullRequest.value?.number).toBe(7)
    wrapper.unmount()
  })
})
