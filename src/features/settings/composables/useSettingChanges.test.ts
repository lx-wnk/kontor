import type { SettingChange } from './useSettingChanges'
import { beforeEach, describe, expect, it, vi } from 'vitest'

let onMessage: (data: string) => void
let fetchInitial: () => Promise<void>
vi.mock('@/composables/useSseResource', () => ({
  createSseResource: (opts: { onMessage: typeof onMessage, fetchInitial: typeof fetchInitial }) => {
    onMessage = opts.onMessage
    fetchInitial = opts.fetchInitial
    return { startStream: vi.fn(), stopStream: vi.fn() }
  },
}))
const refresh = vi.fn()
const ownTiles = { refetch: vi.fn(), reviewing: { value: null as string | null } }
vi.mock('@/features/workspace', () => ({ useWorkspace: () => ({ refresh }), useOwnTiles: () => ownTiles }))

function change(over: Partial<SettingChange>): SettingChange {
  return { id: 'c1', key: 'appearance.mode', before: '', after: 'dark', by: 'session', at: '2026-12-30T10:00:00Z', state: 'active', ...over }
}

async function setup() {
  vi.resetModules()
  const { describeChange, useSettingChanges } = await import('./useSettingChanges')
  const { useToast } = await import('@/composables/useToast')
  const { useSettings } = await import('./useSettings')
  const { toasts } = useToast()
  return { describeChange, toasts, api: useSettingChanges(), settings: useSettings(), send: (c: SettingChange) => onMessage(JSON.stringify({ type: 'setting_changed', change: c })) }
}

const fetchMock = vi.fn(async (_url: string, _init?: RequestInit) => new Response('[]'))

beforeEach(() => {
  localStorage.clear()
  refresh.mockClear()
  ownTiles.refetch.mockClear()
  fetchMock.mockClear()
  vi.stubGlobal('fetch', fetchMock)
  window.matchMedia = vi.fn(() => ({ matches: true, addEventListener: vi.fn() })) as unknown as typeof window.matchMedia
})

describe('useSettingChanges', () => {
  it('applies a theme change at once and offers to undo it', async () => {
    const { send, toasts } = await setup()
    send(change({}))
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(toasts.value).toHaveLength(1)
    expect(toasts.value[0].message).toBe('The Kontor session changed Mode: each browser\'s own → Dark')
    toasts.value[0].action!.run()
    expect(fetchMock).toHaveBeenCalledWith('/api/settings/changes/c1/undo', { method: 'POST' })
  })

  it('reads layout, tiles and theme again on a connect, for what changed while there was none', async () => {
    await setup()
    fetchMock.mockResolvedValueOnce(new Response(JSON.stringify([{ key: 'appearance.mode', value: 'dark' }])))
    await fetchInitial()
    expect(refresh).toHaveBeenCalledOnce()
    expect(ownTiles.refetch).toHaveBeenCalledOnce()
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('offers to review a tile the session built, and only reloads after a decision about one', async () => {
    const { toasts } = await setup()
    onMessage(JSON.stringify({ type: 'own_tile_changed', tile: { id: 'todo', title: 'To do', proposed: false } }))
    expect(ownTiles.refetch).toHaveBeenCalledOnce()
    expect(toasts.value).toHaveLength(0)
    onMessage(JSON.stringify({ type: 'own_tile_changed', tile: { id: 'todo', title: 'To do', proposed: true } }))
    toasts.value[0].action!.run()
    expect(ownTiles.reviewing.value).toBe('todo')
  })

  it('shows one toast for several changes, and none for the same change twice, an undo or the user\'s own', async () => {
    const { send, toasts } = await setup()
    send(change({}))
    send(change({}))
    send(change({ id: 'c2', key: 'workspace.layout', after: '' }))
    expect(refresh).toHaveBeenCalledOnce()
    expect(toasts.value.map(t => t.message)).toEqual(['The Kontor session changed Pages and tiles'])
    send(change({ id: 'c3', after: '', undoes: 'c1' }))
    send(change({ id: 'c4', after: 'light', by: 'you', undoes: 'c1' }))
    expect(toasts.value).toHaveLength(1)
    expect(document.documentElement.dataset.theme).toBe('light')
  })

  it('updates a settings list that is open', async () => {
    const { send, settings } = await setup()
    settings.items.value = [{ key: 'notify.needsYou', type: 'bool', value: 'false', default: 'false', apply: 'live', category: 'notify' }]
    send(change({ key: 'notify.needsYou', before: 'false', after: 'true' }))
    await Promise.resolve()
    expect(settings.items.value[0].value).toBe('true')
  })

  it('names values the way Settings does', async () => {
    const { describeChange } = await setup()
    expect(describeChange(change({ key: 'notify.taskFailed', before: 'false', after: 'true' }))).toBe('A task failed: off → on')
    expect(describeChange(change({ key: 'usage.budget.weekly', before: '0', after: '5000' }))).toBe(`Token budget for 7 days: 0 → ${(5000).toLocaleString()}`)
  })
})
