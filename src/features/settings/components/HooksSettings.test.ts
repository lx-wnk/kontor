import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useHooksBridge } from '../composables/useHooksBridge'
import HooksSettings from './HooksSettings.vue'

function respond(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }))
}

describe('hooksSettings', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    useHooksBridge().bridge.value = null
  })

  it('installs the hooks and then reports them up to date', async () => {
    const calls: string[] = []
    let installed = false
    vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      if (url === '/api/hooks/install') {
        installed = true
        return respond({ changed: true })
      }
      return respond({ hooks: installed ? 'installed' : 'missing', settingsPath: '/h/.claude/settings.json', permissions: false })
    }))
    const w = mount(HooksSettings)
    await flushPromises()
    expect(w.get('[data-testid="hooks-state"]').text()).toContain('Not installed')
    expect(w.text()).toContain('permission prompts stay in the session\'s terminal')

    await w.get('[data-testid="hooks-install"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('POST /api/hooks/install')
    expect(w.get('[data-testid="hooks-state"]').text()).toContain('up to date')
    expect(w.get('[data-testid="hooks-install"]').attributes('disabled')).toBeDefined()
  })
})
