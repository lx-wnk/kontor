import type { OwnTile, OwnTileVersion } from './ownTiles'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { safeStart } from '@/composables/safeStart'
import OwnTileComponent from './components/OwnTile.vue'
import OwnTileFrame from './components/OwnTileFrame.vue'
import OwnTileReview from './components/OwnTileReview.vue'
import { addTile } from './layout'
import { useOwnTiles } from './ownTiles'

const postDecision = vi.fn(async (_url: string, _body: unknown) => new Response('{}'))
const paired = ref<boolean | null>(true)
vi.mock('@/composables/usePairing', () => ({
  postDecision: (url: string, body: unknown) => postDecision(url, body),
  usePairing: () => ({ paired, pairCommand: 'kontor open', address: '', obstacle: null }),
}))

function version(n: number, over: Partial<OwnTileVersion> = {}): OwnTileVersion {
  return { id: `v${n}`, n, title: `Costs ${n}`, reads: ['costs'], colSpan: 5, rowSpan: 3, at: '2026-12-30T10:00:00Z', ...over }
}
const APPROVED = { approvedAt: '2026-12-30T11:00:00Z' }

let served: { enabled: boolean, tiles: OwnTile[] }
const fetchMock = vi.fn(async (url: string) => {
  if (url === '/api/own-tiles')
    return new Response(JSON.stringify(served))
  if (url === '/api/cost/summary')
    return new Response(JSON.stringify({ totalUsd: 3 }))
  if (url === '/api/tasks')
    return new Response('{"error":"broken"}', { status: 500 })
  return new Response(JSON.stringify({ code: '<p>code</p>', hidden: false }))
})

async function serve(tiles: OwnTile[], enabled = true) {
  served = { enabled, tiles }
  await useOwnTiles().refetch()
}

beforeEach(() => {
  vi.stubGlobal('fetch', fetchMock)
  window.matchMedia = vi.fn(() => ({ matches: true, addEventListener: vi.fn() })) as unknown as typeof window.matchMedia
  safeStart.value = null
  paired.value = true
  postDecision.mockClear()
})

describe('own tile in the workspace', () => {
  const show = () => mount(OwnTileComponent, { props: { widget: 'own-costs' } })

  it('runs nothing before the approval and asks for it', async () => {
    await serve([{ id: 'costs', active: '', versions: [version(1)] }])
    const w = show()
    expect(w.find('iframe').exists()).toBe(false)
    expect(w.text()).toContain('It runs once you approve it.')
    await w.get('[data-testid="own-tile-review"]').trigger('click')
    expect(useOwnTiles().reviewing.value).toBe('costs')
  })

  it('keeps running the approved version while a new one waits', async () => {
    await serve([{ id: 'costs', active: 'v1', versions: [version(2), version(1, APPROVED)] }])
    const w = show()
    const frame = w.get('iframe')
    expect(frame.attributes('src')).toBe('/api/own-tiles/costs/versions/v1/frame')
    expect(frame.attributes('sandbox')).toBe('allow-scripts')
    expect(w.text()).toContain('A new version waits for you.')
  })

  it('runs nothing after a safe start or while own tiles are off', async () => {
    const tile = { id: 'costs', active: 'v1', versions: [version(1, APPROVED)] }
    await serve([tile], false)
    expect(show().find('iframe').exists()).toBe(false)
    await serve([tile])
    safeStart.value = 'stuck'
    expect(show().find('iframe').exists()).toBe(false)
  })

  it('can be added to a page with the size the session chose', async () => {
    await serve([{ id: 'costs', active: 'v1', versions: [version(1, APPROVED)] }])
    const added = addTile({ id: 'p', title: 'P', tiles: [] }, 'own-costs')
    expect(added).toMatchObject({ ok: true, value: { tiles: [{ widget: 'own-costs', colSpan: 5, rowSpan: 3 }] } })
  })
})

describe('own tile frame', () => {
  it('sends only the data the version may read, and only to its own frame', async () => {
    const w = mount(OwnTileFrame, { attachTo: document.body, props: { tile: 'costs', version: 'v1', title: 'Costs', reads: ['costs', 'tasks'] } })
    const target = (w.get('iframe').element as HTMLIFrameElement).contentWindow!
    const post = vi.spyOn(target, 'postMessage').mockImplementation(() => {})
    const ready = { kontorTile: 'ready' }
    window.dispatchEvent(new MessageEvent('message', { data: ready, source: window }))
    await flushPromises()
    expect(post).not.toHaveBeenCalled()

    window.dispatchEvent(new MessageEvent('message', { data: ready, source: target }))
    await flushPromises()
    const sent = post.mock.calls.map(c => c[0] as { data?: object }).find(m => m.data)
    expect(sent?.data).toEqual({ costs: { totalUsd: 3 }, errors: { tasks: 'broken' } })
    w.unmount()
  })
})

describe('own tile review', () => {
  const open = () => mount(OwnTileReview, { props: { tile: 'costs' }, global: { stubs: { teleport: true } } })

  it('approves the version on screen and marks what it newly reads', async () => {
    await serve([{ id: 'costs', active: 'v1', versions: [version(2, { reads: ['costs', 'tasks'] }), version(1, APPROVED)] }])
    const w = open()
    await flushPromises()
    expect(w.get('[data-testid="own-tile-reads"]').text()).toBe('Your costs of the last 30 daysYour tasks · new')
    expect(w.get('[data-testid="own-tile-code"]').text()).toBe('<p>code</p>')
    await w.get('[data-testid="own-tile-approve"]').trigger('click')
    expect(postDecision).toHaveBeenCalledWith('/api/own-tiles/costs/versions/v2/approve', {})
  })

  it('does not move on to a version that arrived while the user was looking', async () => {
    await serve([{ id: 'costs', active: '', versions: [version(1)] }])
    const w = open()
    await serve([{ id: 'costs', active: '', versions: [version(2)] }])
    await flushPromises()
    expect(w.text()).toContain('This version is gone')
    expect(w.get('[data-testid="own-tile-approve"]').attributes('disabled')).toBeDefined()
  })

  it('leaves the approval to a paired browser', async () => {
    paired.value = false
    await serve([{ id: 'costs', active: '', versions: [version(1)] }])
    const w = open()
    expect(w.get('[data-testid="own-tile-approve"]').attributes('disabled')).toBeDefined()
    expect(w.find('[data-testid="pairing-hint"]').exists()).toBe(true)
  })
})
