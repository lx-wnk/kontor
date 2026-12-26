import type { HistorySessionRow } from './historyApi'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import SessionDetailModal from '@/components/SessionDetailModal.vue'
import { sessionRow } from '@/features/insights/components/fixtures'
import { COST_UNKNOWN_TITLE } from '@/utils/format'
import HistoryView from './HistoryView.vue'

function row(over: Partial<HistorySessionRow> = {}): HistorySessionRow {
  return { ...sessionRow(), cwd: '/h/kontor', hasTranscript: true, ...over }
}

let rows: HistorySessionRow[]
let total: number
let status: number
const listCalls = () => vi.mocked(fetch).mock.calls.map(c => new URL(String(c[0]), 'http://x')).filter(u => u.pathname === '/api/history/sessions')

function mountView() {
  return mount(HistoryView, { global: { stubs: { SessionDetailModal: true } } })
}

beforeEach(() => {
  vi.useFakeTimers()
  rows = [
    row({ sessionId: 'a', title: 'Fix flaky stream test', projectName: 'kontor', costUsd: 5.2, costSource: 'estimate', agentMs: 120_000 }),
    row({ sessionId: 'b', title: '', projectName: 'homepage', costUsd: 0, costSource: '', agentMs: 0, agentTimeSource: '' }),
  ]
  total = 120
  status = 200
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    const offset = Number(new URL(url, 'http://x').searchParams.get('offset') ?? 0)
    return {
      ok: status === 200,
      status,
      json: async () => (url.startsWith('/api/history/sessions') ? { rows, total, limit: 50, offset } : { messages: [] }),
    }
  }))
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('historyView', () => {
  it('shows title, project, agent time and cost, and a dash for what is not known yet', async () => {
    const w = mountView()
    await flushPromises()
    expect(w.findAll('th').map(h => h.text())).toEqual(['Session', 'Project', 'Ended', 'Agent time', 'Cost'])
    const [first, second] = w.findAll('tbody tr').map(r => r.findAll('td').map(c => c.text()))
    expect(first[0]).toBe('Fix flaky stream test')
    expect(first[1]).toBe('kontor')
    expect(first[4]).toContain('5.20')
    expect(second[0]).toBe('b')
    expect(second.slice(3)).toEqual(['—', '—'])
    w.unmount()
  })

  it('marks a cost that misses the usage of a model without a price', async () => {
    rows = [
      row({ costUsd: 1.5, costSource: 'estimate', costUnknownModel: true }),
      row({ sessionId: 'b', costUsd: 0, costSource: 'estimate', costUnknownModel: true }),
    ]
    const w = mountView()
    await flushPromises()
    const cells = w.findAll('tbody tr').map(r => r.findAll('td')[4])
    expect(cells.map(c => c.text())).toEqual(['incomplete≥ $1.50', 'incomplete?'])
    expect(cells[1].attributes('title')).toBe(COST_UNKNOWN_TITLE)
    w.unmount()
  })

  it('searches on the server and starts at the first page again', async () => {
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="page-next"]').trigger('click')
    await flushPromises()
    expect(listCalls().at(-1)!.searchParams.get('offset')).toBe('50')
    expect(w.text()).toContain('51–100 of 120')

    rows = []
    total = 0
    await w.get('input[type="search"]').setValue(' router ')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(listCalls().at(-1)!.search).toBe('?q=router&limit=50&offset=0')
    expect(w.get('[data-testid="history-empty"]').text()).toContain('No past sessions match “router”')
    w.unmount()
  })

  it('goes back to the first page when the list shrank below the current one', async () => {
    const w = mountView()
    await flushPromises()
    rows = []
    await w.get('[data-testid="page-next"]').trigger('click')
    await flushPromises()
    expect(listCalls().map(u => u.searchParams.get('offset'))).toEqual(['0', '50', '0'])
    w.unmount()
  })

  it('says when the list cannot be loaded and recovers on the next poll', async () => {
    status = 500
    const w = mountView()
    await flushPromises()
    expect(w.get('[data-testid="history-error"]').text()).toContain('HTTP 500')
    expect(w.find('[data-testid="history-empty"]').exists()).toBe(false)
    status = 200
    await vi.advanceTimersByTimeAsync(15_000)
    await flushPromises()
    expect(w.find('[data-testid="history-error"]').exists()).toBe(false)
    expect(w.findAll('[data-testid="history-open"]')).toHaveLength(2)
    w.unmount()
  })

  it('opens the session detail for resuming when a row is activated', async () => {
    const w = mountView()
    await flushPromises()
    await w.get('[data-testid="history-open"]').trigger('click')
    const modal = w.findComponent({ name: 'SessionDetailModal' })
    expect(modal.props('open')).toBe(true)
    expect((modal.props('session') as HistorySessionRow).sessionId).toBe('a')
    w.unmount()
  })
})

describe('sessionDetailModal', () => {
  const mountModal = async (session: HistorySessionRow) => {
    const w = mount(SessionDetailModal, { props: { open: false, session, homeDir: '/h' }, global: { stubs: { teleport: true } } })
    await w.setProps({ open: true })
    await flushPromises()
    return w
  }

  it('resumes from the folder the session started in', async () => {
    const w = await mountModal(row({ sessionId: 'a', projectPath: '/h/elsewhere', cwd: '/h/kontor' }))
    await w.get('input').setValue('go on')
    await w.get('footer button').trigger('click')
    const call = vi.mocked(fetch).mock.calls.find(c => c[0] === '/api/agents/spawn')!
    expect(JSON.parse(String(call[1]!.body))).toMatchObject({ cwd: '/h/kontor', resumeSessionId: 'a' })
    w.unmount()
  })

  it('offers no resume when the transcript is gone', async () => {
    const w = await mountModal(row({ hasTranscript: false, cwd: '' }))
    expect(w.find('[data-testid="transcript-gone"]').exists()).toBe(true)
    expect(w.find('footer').exists()).toBe(false)
    expect(fetch).not.toHaveBeenCalled()
    w.unmount()
  })

  it('offers no resume without a folder to resume in, but still shows the transcript', async () => {
    const w = await mountModal(row({ cwd: '' }))
    expect(w.find('footer').exists()).toBe(false)
    expect(fetch).toHaveBeenCalled()
    w.unmount()
  })

  it('shows a question mark when the whole cost is unknown', async () => {
    const w = await mountModal(row({ costUsd: 0, costUnknownModel: true }))
    expect(w.get('[data-testid="session-cost"]').text()).toBe('incomplete?')
    w.unmount()
  })

  it('marks an estimated cost as the table does', async () => {
    const w = await mountModal(row({ costSource: 'estimate', costUsd: 5.2 }))
    expect(w.get('[data-testid="session-cost"]').text()).toContain('≈')
    w.unmount()
  })
})
