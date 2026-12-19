import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { resetGitHubInbox, SEEN_AT_KEY, useGitHubFresh } from './useGitHubInbox'

const body = { repos: [{ repo: 'a/app', pullRequests: [
  { number: 1, title: 'New', author: 'x', url: 'u', draft: false, updatedAt: '2026-12-19T10:00:00Z' },
  { number: 2, title: 'Old', author: 'x', url: 'u', draft: false, updatedAt: '2026-12-01T10:00:00Z' },
] }] }

async function settle() {
  await vi.waitFor(() => expect(fetch).toHaveBeenCalled())
  await nextTick()
  await new Promise(r => setTimeout(r, 0))
}

describe('useGitHubFresh', () => {
  beforeEach(() => {
    localStorage.clear()
    resetGitHubInbox()
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body))))
  })

  it('counts items updated after the stored visit and clears on markSeen', async () => {
    localStorage.setItem(SEEN_AT_KEY, String(Date.parse('2026-12-10T00:00:00Z')))
    resetGitHubInbox()
    const { fresh, markSeen } = useGitHubFresh()
    await settle()
    expect(fresh.value).toBe(1)
    markSeen()
    expect(fresh.value).toBe(0)
    expect(Number(localStorage.getItem(SEEN_AT_KEY))).toBeGreaterThan(Date.parse('2026-12-19T10:00:00Z'))
  })

  it('starts the visit clock on the first ever load instead of badging everything', async () => {
    const { fresh } = useGitHubFresh()
    await settle()
    expect(fresh.value).toBe(0)
    expect(localStorage.getItem(SEEN_AT_KEY)).not.toBeNull()
  })
})
