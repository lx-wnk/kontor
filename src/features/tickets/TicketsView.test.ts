import type { JiraTicketList } from './ticketsApi'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { OPEN_SETTINGS, OPEN_TASK } from '@/composables/openTask'
import TicketsView from './TicketsView.vue'

const tasks = ref<any[]>([])
vi.mock('@/features/pipeline', () => ({ useTasks: () => ({ tasks }) }))

const ticket = (key: string, connectionId = 'j1') => ({ key, title: `About ${key}`, url: `https://x.example/browse/${key}`, type: 'Bug', status: 'To Do', statusCategory: 'new', priority: '', assignee: '', updated: '2026-12-29T10:00:00Z', connectionId, connectionName: connectionId, allowedProjects: [] })
let answer: JiraTicketList
const fetchMock = vi.fn()
const openTask = vi.fn()
const openSettings = vi.fn()

beforeEach(() => {
  tasks.value = []
  answer = { configured: true, tickets: [ticket('AB-1'), ticket('AB-1', 'j2')], more: false, failures: [] }
  fetchMock.mockReset().mockImplementation(async () => ({ ok: true, status: 200, json: async () => answer }))
  vi.stubGlobal('fetch', fetchMock)
})

async function mountView() {
  const w = mount(TicketsView, { global: { provide: { [OPEN_TASK as symbol]: openTask, [OPEN_SETTINGS as symbol]: openSettings } } })
  await flushPromises()
  return w
}

describe('ticketsView', () => {
  it('shows the task of a ticket only at the connection it is linked through', async () => {
    tasks.value = [{ id: 't1', title: 'T', currentStage: 'implementation', ticket: { key: 'AB-1', url: '', connectionId: 'j2' } }]
    const w = await mountView()
    const rows = w.findAll('[data-testid="ticket-AB-1"]')
    expect(rows.map(r => r.findAll('[data-testid="ticket-task"]').length)).toEqual([0, 1])
    await rows[1].get('[data-testid="ticket-task"]').trigger('click')
    expect(openTask).toHaveBeenCalledWith('t1')
    await rows[0].get('[data-testid="ticket-new-task"]').trigger('click')
    expect(w.emitted('createTask')?.[0]).toEqual([answer.tickets[0]])
  })

  it('names a connection that failed instead of claiming that there is nothing', async () => {
    answer = { configured: true, tickets: [], more: false, failures: [{ connectionName: 'Work', message: 'Jira rejected the email or token' }] }
    const w = await mountView()
    expect(w.get('[data-testid="tickets-failure"]').text()).toContain('Work: Jira rejected')
    expect(w.text()).not.toContain('No open tickets')
  })

  it('leads to the settings while no Jira is connected', async () => {
    answer = { configured: false, tickets: [], more: false, failures: [] }
    const w = await mountView()
    await w.get('[data-testid="tickets-unconfigured"] button').trigger('click')
    expect(openSettings).toHaveBeenCalledWith('tracker')
  })

  it('keeps the answer to the latest filter when an earlier one comes in later', async () => {
    let finishFirst = (_: unknown) => {}
    fetchMock.mockReturnValueOnce(new Promise(r => finishFirst = r))
    const w = await mountView()
    await w.get('[data-testid="tickets-everyone"]').trigger('click')
    await flushPromises()
    expect(fetchMock.mock.calls[1][0]).toContain('everyone=true')
    finishFirst({ ok: true, json: async () => ({ ...answer, tickets: [ticket('OLD-1')] }) })
    await flushPromises()
    expect(w.find('[data-testid="ticket-OLD-1"]').exists()).toBe(false)
    expect(w.findAll('.tk-row')).toHaveLength(2)
  })
})
