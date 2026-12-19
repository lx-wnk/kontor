import type { UpdateStatus } from '../composables/useUpdate'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useSettings } from '../composables/useSettings'
import { useUpdate } from '../composables/useUpdate'
import UpdateSettings from './UpdateSettings.vue'

const latest = { version: '0.2.0', prerelease: false, notes: '### Added\n- a thing', url: 'https://github.com/lx-wnk/kontor/releases/tag/v0.2.0', publishedAt: '' }

const beta = { key: 'updates.prerelease', type: 'bool', value: 'false', default: 'false', apply: 'live', category: 'updates' }

function serve(status: UpdateStatus, calls: string[] = [], afterSave?: UpdateStatus, failUpdate = false) {
  let saved = false
  vi.stubGlobal('fetch', vi.fn((url: string, init?: RequestInit) => {
    calls.push(`${init?.method ?? 'GET'} ${url}${init?.body ? ` ${init.body}` : ''}`)
    let body: unknown = saved && afterSave ? afterSave : status
    if (url === '/api/update/apply') {
      body = { status: 'restarting' }
    }
    else if (url === '/api/settings') {
      body = [beta]
    }
    else if (url === '/api/settings/updates.prerelease') {
      saved = true
      body = { key: beta.key, value: 'true', applied: 'live' }
    }
    if (url === '/api/update' && failUpdate)
      return Promise.resolve(new Response('{"error":"down"}', { status: 500 }))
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

  it('labels a release candidate and lets you opt in to the beta channel', async () => {
    const calls: string[] = []
    const rc = { ...latest, version: '0.4.0-rc.1', prerelease: true }
    serve({ current: '0.1.0', enabled: true, available: true, method: 'self', latest }, calls, { current: '0.1.0', enabled: true, available: true, method: 'self', latest: rc })
    const w = mount(UpdateSettings)
    await flushPromises()
    expect(w.find('[data-testid="update-rc"]').exists()).toBe(false)
    const toggle = w.get('[data-testid="update-prerelease-toggle"]')
    expect(toggle.attributes('aria-checked')).toBe('false')
    expect(w.text()).toContain('Beta: release candidates')
    await toggle.trigger('click')
    await flushPromises()
    expect(calls).toContain('PATCH /api/settings/updates.prerelease {"value":"true"}')
    expect(calls.at(-1)).toBe('GET /api/update')
    expect(toggle.attributes('aria-checked')).toBe('true')
    expect(w.get('[data-testid="update-state"]').text()).toContain('0.4.0-rc.1 is available')
    expect(w.get('[data-testid="update-rc"]').text()).toBe('Release candidate')
  })

  it('shows the beta switch when the update status does not load', async () => {
    serve({ current: '0.1.0', enabled: true, available: false, method: 'self' }, [], undefined, true)
    const w = mount(UpdateSettings)
    await flushPromises()
    expect(w.text()).toContain('Loading…')
    expect(w.get('[data-testid="update-prerelease-toggle"]').attributes('aria-checked')).toBe('false')
  })

  it('refreshes the update status when the beta setting is saved elsewhere, e.g. Advanced › Raw keys', async () => {
    const calls: string[] = []
    const rc = { ...latest, version: '0.4.0-rc.1', prerelease: true }
    serve({ current: '0.1.0', enabled: true, available: false, method: 'self', latest: { ...latest, version: '0.1.0' } }, calls, { current: '0.1.0', enabled: true, available: true, method: 'self', latest: rc })
    const w = mount(UpdateSettings)
    await flushPromises()
    expect(w.find('[data-testid="update-rc"]').exists()).toBe(false)
    await useSettings().update('updates.prerelease', 'true') // a second useSettings instance, as AppSettings has
    await flushPromises()
    expect(calls.at(-1)).toBe('GET /api/update')
    expect(w.get('[data-testid="update-rc"]').text()).toBe('Release candidate')
  })
})
