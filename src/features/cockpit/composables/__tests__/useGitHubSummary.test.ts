import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useGitHubSummary } from '../useGitHubSummary'

// Each summary request stays open until the test answers it, so a write can land mid-flight.
function controlledFetch() {
  const pending: { url: string, answer: (repos: string[]) => void }[] = []
  vi.stubGlobal('fetch', vi.fn((url: string) => new Promise<Response>((resolve) => {
    pending.push({ url, answer: repos => resolve(new Response(JSON.stringify({ repos: repos.map(repo => ({ repo, pullRequests: [] })) }))) })
  })))
  return pending
}

describe('useGitHubSummary fetchSummary', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('joins an in-flight read when nothing changed', async () => {
    const pending = controlledFetch()
    const s = useGitHubSummary()
    const a = s.fetchSummary()
    const b = s.fetchSummary()
    expect(pending).toHaveLength(1)
    pending[0].answer(['a/one'])
    await Promise.all([a, b])
    expect(s.repos.value.map(r => r.repo)).toEqual(['a/one'])
  })

  it('after a write, never answers with the read that was in flight before it', async () => {
    const pending = controlledFetch()
    const s = useGitHubSummary()
    void s.fetchSummary()
    // The user excludes noisy/app while the mount read is still open.
    let settled = false
    const afterWrite = s.fetchSummary({ afterWrite: true }).then(() => {
      settled = true
    })
    expect(pending).toHaveLength(1)

    pending[0].answer(['noisy/app', 'mine/app'])
    await flushPromises()
    // The stale answer is not the one the writer waits for: a second read starts only now.
    expect(settled).toBe(false)
    expect(pending).toHaveLength(2)

    pending[1].answer(['mine/app'])
    await afterWrite
    expect(s.repos.value.map(r => r.repo)).toEqual(['mine/app'])
  })

  it('keeps a refresh asked for while a cached read is in flight', async () => {
    const pending = controlledFetch()
    const s = useGitHubSummary()
    void s.fetchSummary()
    const refreshed = s.fetchSummary({ refresh: true })
    pending[0].answer([])
    await flushPromises()
    expect(pending.map(p => p.url)).toEqual(['/api/github/summary', '/api/github/summary?refresh=1'])
    pending[1].answer(['a/one'])
    await refreshed
    // A plain read joins the refresh instead of costing another round of searches.
    void s.fetchSummary({ refresh: true })
    void s.fetchSummary()
    expect(pending).toHaveLength(3)
  })

  it('keeps the last answer on screen while it asks again', async () => {
    const pending = controlledFetch()
    const s = useGitHubSummary()
    const first = s.fetchSummary()
    expect(s.loaded.value).toBe(false)
    pending[0].answer(['a/one'])
    await first
    void s.fetchSummary()
    expect([s.loaded.value, s.loading.value, s.repos.value.map(r => r.repo)]).toEqual([true, true, ['a/one']])
  })
})
