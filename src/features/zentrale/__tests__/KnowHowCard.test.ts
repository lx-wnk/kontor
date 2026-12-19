import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'

vi.mock('@/features/agents', () => ({ useAgents: () => ({ agents: ref([]) }) }))

const fetchMock = vi.fn()
const CONNECT = 'Connect your Obsidian vault'

async function mountCard() {
  vi.resetModules()
  const { default: KnowHowCard } = await import('../KnowHowCard.vue')
  return mount(KnowHowCard)
}

describe('knowHowCard', () => {
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows a neutral loading line, not the connect prompt, until the first answer', async () => {
    let answer!: (r: Response) => void
    fetchMock.mockReturnValue(new Promise<Response>((resolve) => {
      answer = resolve
    }))
    const w = await mountCard()
    expect(w.text()).toContain('Loading notes…')
    expect(w.text()).not.toContain(CONNECT)
    answer(new Response(JSON.stringify({ configured: false, refs: [] })))
    await flushPromises()
    expect(w.text()).toContain(CONNECT)
  })

  it('shows the failure, not the connect prompt, when the read fails', async () => {
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ error: 'vault unreachable' }), { status: 502 }))
    const w = await mountCard()
    await flushPromises()
    expect(w.get('[data-testid="zentrale-knowhow-error"]').text()).toBe('vault unreachable')
    expect(w.text()).not.toContain(CONNECT)
  })
})
