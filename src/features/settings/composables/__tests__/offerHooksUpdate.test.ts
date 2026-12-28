import { flushPromises } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

describe('offerHooksUpdate', () => {
  beforeEach(() => vi.resetModules())

  async function start(hooks: string) {
    const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => ({ ok: true, status: 200, json: async () => ({ hooks }) }))
    vi.stubGlobal('fetch', fetchMock)
    const { offerHooksUpdate } = await import('../useHooksBridge')
    const { useToast } = await import('@/composables/useToast')
    await offerHooksUpdate()
    return { fetchMock, toasts: useToast().toasts }
  }

  it('offers to replace hooks of an older version and installs only on the click', async () => {
    const { fetchMock, toasts } = await start('outdated')
    expect(toasts.value).toHaveLength(1)
    expect(fetchMock.mock.calls.map(c => c[0])).toEqual(['/api/hooks/bridge'])
    toasts.value[0]!.action!.run()
    await flushPromises()
    expect(fetchMock.mock.calls[1]![0]).toBe('/api/hooks/install')
  })

  it.each(['installed', 'missing'])('says nothing when they are %s', async (state) => {
    expect((await start(state)).toasts.value).toHaveLength(0)
  })
})
