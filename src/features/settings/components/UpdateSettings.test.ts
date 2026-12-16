import type { UpdateStatus } from '../composables/useUpdate'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useUpdate } from '../composables/useUpdate'
import UpdateSettings from './UpdateSettings.vue'

const latest = { version: '0.2.0', notes: '### Added\n- a thing', url: 'https://github.com/lx-wnk/kontor/releases/tag/v0.2.0', publishedAt: '' }

function serve(status: UpdateStatus, calls: string[] = []) {
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    calls.push(`${init?.method ?? 'GET'} ${url}`)
    const body = url === '/api/update/apply' ? { status: 'restarting' } : status
    return Promise.resolve(new Response(JSON.stringify(body), { status: url === '/api/update/apply' ? 202 : 200 }))
  }))
}

describe('updateSettings', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    useUpdate().status.value = null
  })

  it('updates an installer copy in place and shows what is new', async () => {
    const calls: string[] = []
    serve({ current: '0.1.0', enabled: true, available: true, method: 'self', latest }, calls)
    const w = mount(UpdateSettings)
    await flushPromises()
    expect(w.get('[data-testid="update-state"]').text()).toContain('0.2.0 is available')
    expect(w.text()).toContain('a thing')
    await w.get('[data-testid="update-apply"]').trigger('click')
    await flushPromises()
    expect(calls).toContain('POST /api/update/apply')
  })

  it('gives a Homebrew copy the brew command instead of a button', async () => {
    serve({ current: '0.1.0', enabled: true, available: true, method: 'homebrew', command: 'brew upgrade --cask lx-wnk/tap/kontor', latest })
    const w = mount(UpdateSettings)
    await flushPromises()
    expect(w.find('[data-testid="update-apply"]').exists()).toBe(false)
    expect(w.get('[data-testid="update-command"]').text()).toBe('brew upgrade --cask lx-wnk/tap/kontor')
  })
})
