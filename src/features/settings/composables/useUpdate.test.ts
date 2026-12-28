import type { UpdateStatus } from './useUpdate'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const beginReconnect = vi.fn()
vi.mock('@/composables/useServerReconnect', () => ({ useServerReconnect: () => ({ beginReconnect }) }))
const success = vi.fn()
vi.mock('@/composables/useToast', () => ({ toast: { success } }))

const latest = { version: '0.2.0', prerelease: false, notes: '', url: '', publishedAt: '' }
const idle: UpdateStatus = { current: '0.1.0', enabled: true, available: true, skipped: false, method: 'self', latest }
const at = (state: NonNullable<UpdateStatus['progress']>['state']): UpdateStatus => ({ ...idle, progress: { state, version: '0.2.0', done: 0, total: 0 } })

/** GET /api/update answers with each of `answers` in turn, the last one from then on. */
function serve(...answers: (UpdateStatus | Error)[]) {
  vi.stubGlobal('fetch', vi.fn((_url: string, init?: RequestInit) => {
    if (init?.method === 'POST')
      return Promise.resolve(new Response('{}', { status: 202 }))
    const next = answers.length > 1 ? answers.shift()! : answers[0]
    return next instanceof Error ? Promise.reject(next) : Promise.resolve(new Response(JSON.stringify(next)))
  }))
}

describe('useUpdate', () => {
  beforeEach(() => {
    vi.resetModules() // the status is a module singleton
    vi.useFakeTimers()
    localStorage.clear()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.clearAllMocks()
  })

  async function use() {
    const { useUpdate } = await import('./useUpdate')
    const update = useUpdate()
    await flushPromises()
    return update
  }

  it('follows the update and waits for the new server once the old one is gone', async () => {
    serve(idle, at('downloading'), at('restarting'), new TypeError('Failed to fetch'))
    const { status, apply } = await use()
    void apply()
    await flushPromises()
    expect(status.value?.progress?.state).toBe('downloading')
    await vi.advanceTimersByTimeAsync(500)
    expect(beginReconnect).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(500)
    expect(beginReconnect).toHaveBeenCalledWith(true)
  })

  it('notices a restart that fell between two polls', async () => {
    serve(idle, at('restarting'), { ...idle, current: '0.2.0', available: false })
    const { apply } = await use()
    void apply()
    await vi.advanceTimersByTimeAsync(500)
    expect(beginReconnect).toHaveBeenCalledWith(true)
  })

  it('stops following a failed or cancelled update', async () => {
    for (const end of [at('failed'), idle]) {
      vi.resetModules()
      serve(idle, at('downloading'), end)
      const { apply } = await use()
      const done = apply()
      await vi.advanceTimersByTimeAsync(500)
      await done
      expect(beginReconnect).not.toHaveBeenCalled()
    }
  })

  it('confirms the update once, on the page that comes up with the new version', async () => {
    localStorage.setItem('kontor-update-requested', '0.2.0')
    serve(idle)
    await use()
    expect(success).not.toHaveBeenCalled()
    vi.resetModules()
    serve({ ...idle, current: '0.2.0', available: false })
    await use()
    expect(success).toHaveBeenCalledWith('Kontor was updated to 0.2.0.')
    expect(localStorage.getItem('kontor-update-requested')).toBeNull()
  })
})
