import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ToolSequences from './ToolSequences.vue'

function stubPatterns(body: unknown, ok = true) {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue({ ok, status: ok ? 200 : 500, json: async () => body }))
}

afterEach(() => vi.unstubAllGlobals())

describe('toolSequences', () => {
  it('lists the most frequent sequences first, as a chain of tools', async () => {
    stubPatterns({ patterns: [
      { tools: 'Read → Edit → Bash', frequency: 10 },
      { tools: 'Grep → Read → Edit', frequency: 40 },
    ] })
    const w = mount(ToolSequences)
    await flushPromises()
    const rows = w.findAll('[data-testid="tool-sequence"]')
    expect(rows).toHaveLength(2)
    expect(rows[0].findAll('code').map(c => c.text())).toEqual(['Grep', 'Read', 'Edit'])
    expect(rows[0].text()).toContain('×40')
  })

  it('shows at most five', async () => {
    stubPatterns({ patterns: Array.from({ length: 8 }, (_, i) => ({ tools: `A${i} → B`, frequency: i + 1 })) })
    const w = mount(ToolSequences)
    await flushPromises()
    expect(w.findAll('[data-testid="tool-sequence"]')).toHaveLength(5)
  })

  it('says so when there is no data, and when loading fails', async () => {
    stubPatterns({ patterns: [] })
    const empty = mount(ToolSequences)
    await flushPromises()
    expect(empty.text()).toContain('No tool sequences yet')

    stubPatterns({}, false)
    const failed = mount(ToolSequences)
    await flushPromises()
    expect(failed.find('[role="alert"]').text()).toContain('HTTP 500')
  })

  it('asks the server to recompute the sequences from Refresh', async () => {
    stubPatterns({ patterns: [] })
    const w = mount(ToolSequences)
    await flushPromises()
    await w.get('[data-testid="tool-sequences-refresh"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(fetch).mock.calls.some(([url, init]) => url === '/api/analytics/patterns/refresh' && init?.method === 'POST')).toBe(true)
  })
})
