import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import TaskTicket from '@/features/pipeline/components/task/TaskTicket.vue'
import { TaskRefKey } from '@/features/pipeline/composables/taskModalContext'

const fetchMock = vi.fn()
const puts = () => fetchMock.mock.calls.filter(c => c[1]?.method === 'PUT').map(c => [c[0], JSON.parse(c[1].body)])

beforeEach(() => {
  fetchMock.mockReset().mockResolvedValue({ ok: true, status: 200, json: async () => ({}) })
  vi.stubGlobal('fetch', fetchMock)
})

const mountFor = (ticket: unknown) => mount(TaskTicket, { global: { provide: { [TaskRefKey as symbol]: ref({ id: 't1', ticket }) } } })

describe('taskTicket', () => {
  it('links a ticket, with the connection the user picks when several fit', async () => {
    fetchMock.mockResolvedValueOnce({ ok: false, status: 409, json: async () => ({ error: 'several', connections: [{ id: 'j1', name: 'Work', baseUrl: '' }] }) })
    const w = mountFor(null)
    await w.get('[data-testid="task-ticket-input"]').setValue(' AB-1 ')
    await w.get('form').trigger('submit')
    await flushPromises()
    await w.get('[data-testid="jira-choice"] button').trigger('click')
    await flushPromises()
    expect(puts()).toEqual([
      ['/api/tasks/t1/ticket', { ref: 'AB-1' }],
      ['/api/tasks/t1/ticket', { ref: 'AB-1', connectionId: 'j1' }],
    ])
  })

  it('shows the linked ticket and unlinks it', async () => {
    const w = mountFor({ key: 'AB-1', url: 'https://x.example/browse/AB-1', connectionId: 'j1' })
    expect(w.get('[data-testid="task-ticket-link"]').attributes('href')).toBe('https://x.example/browse/AB-1')
    await w.get('[data-testid="task-ticket-unlink"]').trigger('click')
    await flushPromises()
    expect(puts()).toEqual([['/api/tasks/t1/ticket', { ref: '' }]])
  })

  it.each([
    [{ started: true, pullRequest: 'u' }, 'reported the pull request'],
    [{ merged: 'u', waiting: true }, 'no other task'],
    [{ merged: 'u', closed: true }, 'finished the ticket'],
  ])('says what Kontor wrote into it: %o', (report, text) => {
    const w = mountFor({ key: 'AB-1', url: 'u', connectionId: 'j1', report })
    expect(w.get('[data-testid="task-ticket-reported"]').text()).toContain(text)
    expect(w.find('[data-testid="task-ticket-error"]').exists()).toBe(false)
  })

  it('says why the ticket is not up to date', () => {
    const w = mountFor({ key: 'AB-1', url: 'u', connectionId: 'j1', report: { error: 'Several statuses fit.' } })
    expect(w.get('[data-testid="task-ticket-error"]').text()).toContain('Several statuses fit.')
  })
})
