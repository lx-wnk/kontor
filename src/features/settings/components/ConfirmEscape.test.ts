import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ApiKeysPanel from './ApiKeysPanel.vue'
import PermissionPresetsPanel from './PermissionPresetsPanel.vue'

// The dialog closes on Escape; an open inline confirm must take that first Escape itself.
const KEY = { id: 'k1', name: 'CI', scopes: ['tasks:read'], active: true, userId: null, createdAt: '2026-01-01T00:00:00Z', lastUsedAt: null }
const PRESET = { projectCwd: '/repo/app', entries: [{ tool: 'Bash', pattern: null }] }

function escape() {
  document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
}

describe('escape with an inline confirm open', () => {
  afterEach(() => vi.unstubAllGlobals())

  it.each([
    ['ApiKeysPanel', ApiKeysPanel, KEY, 'Revoke'],
    ['ApiKeysPanel (regenerate)', ApiKeysPanel, KEY, 'Regenerate'],
    ['PermissionPresetsPanel', PermissionPresetsPanel, PRESET, 'Reset'],
  ] as const)('%s: first Escape cancels the confirm, the next reaches the dialog', async (_n, comp, row, trigger) => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ ok: true, status: 200, json: async () => [row] })))
    const w = mount(comp, { attachTo: document.body })
    await flushPromises()
    const reachedDialog = vi.fn()
    window.addEventListener('keydown', reachedDialog)

    await w.findAll('button').find(b => b.text() === trigger)!.trigger('click')
    expect(w.findAll('button').some(b => b.text().includes('Confirm') || b.text().includes('Yes, reset'))).toBe(true)

    escape()
    await flushPromises()
    expect(w.findAll('button').some(b => b.text().includes('Confirm') || b.text().includes('Yes, reset'))).toBe(false)
    expect(reachedDialog).not.toHaveBeenCalled()

    escape()
    expect(reachedDialog).toHaveBeenCalledTimes(1)
    window.removeEventListener('keydown', reachedDialog)
    w.unmount()
  })
})
