import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import HistoryView from './HistoryView.vue'

const rows = [
  { sessionId: 'aaaaaaaa-1', projectPath: '/h/kontor', projectName: 'kontor', lastModified: '2026-12-18T10:00:00Z', model: 'claude-x', firstPrompt: 'Fix flaky stream test', lastResponse: null, totalInputTokens: 0, totalOutputTokens: 0, costEstimate: 5.2, isRunning: false },
  { sessionId: 'bbbbbbbb-2', projectPath: '/h/homepage', projectName: 'homepage', lastModified: '2026-12-17T10:00:00Z', model: null, firstPrompt: null, lastResponse: null, totalInputTokens: 0, totalOutputTokens: 0, costEstimate: 0, isRunning: false },
  { sessionId: 'cccccccc-3', projectPath: '/h/live', projectName: 'live', lastModified: '2026-12-18T11:00:00Z', model: null, firstPrompt: 'running now', lastResponse: null, totalInputTokens: 0, totalOutputTokens: 0, costEstimate: 0, isRunning: true },
]

beforeEach(() => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => ({
    ok: true,
    status: 200,
    json: async () => (url === '/api/sessions' ? rows : {}),
  })))
})
afterEach(() => vi.unstubAllGlobals())

describe('historyView', () => {
  it('renders past sessions as a table with where-label and outcome pill', async () => {
    const w = mount(HistoryView, { global: { stubs: { SessionDetailModal: true } } })
    await flushPromises()
    const headers = w.findAll('th').map(h => h.text())
    expect(headers).toEqual(['Session', 'Project', 'Where', 'Ended', 'Cost', 'Outcome'])
    const body = w.findAll('tbody tr')
    expect(body).toHaveLength(2)
    expect(body[0].text()).toContain('Fix flaky stream test')
    expect(body[0].find('.k-where').text()).toContain('This Mac')
    expect(body[0].find('.k-pill').text()).toBe('Unknown')
    expect(body[0].find('.k-pill').classes()).toContain('k-pill--idle')
    // no prompt: falls back to the project name
    expect(body[1].find('[data-testid="history-open"]').text()).toBe('homepage')
  })

  it('filters in place and explains an empty result', async () => {
    const w = mount(HistoryView, { global: { stubs: { SessionDetailModal: true } } })
    await flushPromises()
    await w.get('input[type="search"]').setValue('homepage')
    expect(w.findAll('tbody tr')).toHaveLength(1)
    await w.get('input[type="search"]').setValue('nothing-like-this')
    expect(w.get('[data-testid="history-empty"]').text()).toContain('No past sessions match')
  })

  it('opens the session detail for resuming when a row is activated', async () => {
    const w = mount(HistoryView, { global: { stubs: { SessionDetailModal: true } } })
    await flushPromises()
    await w.get('[data-testid="history-open"]').trigger('click')
    const modal = w.findComponent({ name: 'SessionDetailModal' })
    expect(modal.props('open')).toBe(true)
    expect((modal.props('session') as { sessionId: string }).sessionId).toBe('aaaaaaaa-1')
  })
})
