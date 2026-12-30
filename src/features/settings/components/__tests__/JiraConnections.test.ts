import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import JiraConnections from '../JiraConnections.vue'

vi.mock('@/composables/useProjects', () => ({
  useProjects: () => ({ projects: { value: [{ id: 'p1', name: 'Website' }] } }),
}))

const WORK = { id: 'j1', name: 'Work', baseUrl: 'https://work.example', email: 'me@work.example', allowedProjects: ['p1', 'gone-project'], startStatus: '', doneStatus: 'QA' }

async function panel(list: unknown[], answer = () => new Response('{}')) {
  const fetchMock = vi.fn(async (_url: string, init?: RequestInit) =>
    init?.method === 'GET' ? new Response(JSON.stringify(list)) : answer())
  vi.stubGlobal('fetch', fetchMock)
  const w = mount(JiraConnections)
  await flushPromises()
  const writes = () => fetchMock.mock.calls
    .filter(([, init]) => init?.method !== 'GET')
    .map(([url, init]) => [init!.method, url, init!.body && JSON.parse(init!.body as string)])
  return { w, writes }
}

afterEach(() => vi.unstubAllGlobals())

describe('jiraConnections', () => {
  it('adds a connection limited to a project', async () => {
    const { w, writes } = await panel([])
    expect(w.find('[data-testid="jira-empty"]').exists()).toBe(true)
    await w.get('[data-testid="jira-add"]').trigger('click')
    await w.get('#jira-name').setValue('Work')
    await w.get('#jira-url').setValue('https://work.example')
    await w.get('#jira-email').setValue('me@work.example')
    await w.get('#jira-token').setValue('secret')
    await w.get('#jira-done').setValue('Done')
    await w.get('input[type="checkbox"]').setValue(true)
    await w.get('[data-testid="jira-form"]').trigger('submit')
    await flushPromises()
    expect(writes()).toEqual([['POST', '/api/tracker/jira-connections', { name: 'Work', baseUrl: 'https://work.example', email: 'me@work.example', token: 'secret', allowedProjects: ['p1'], startStatus: '', doneStatus: 'Done' }]])
    expect(w.find('[data-testid="jira-form"]').exists()).toBe(false)
  })

  it('edits without the token and keeps a removed project in the list', async () => {
    const { w, writes } = await panel([WORK])
    expect(w.get('[data-testid="jira-connection"]').text()).toContain('Website, Removed project')
    await w.get('[data-testid="jira-edit"]').trigger('click')
    expect(w.findAll('input[type="checkbox"]')).toHaveLength(2)
    await w.get('[data-testid="jira-form"]').trigger('submit')
    await flushPromises()
    const { id, ...rest } = WORK
    expect(writes()).toEqual([['PUT', `/api/tracker/jira-connections/${id}`, { ...rest, token: '' }]])
  })

  it('keeps the form open and says why saving failed', async () => {
    const { w } = await panel([WORK], () => new Response(JSON.stringify({ error: 'enter the API token again' }), { status: 400 }))
    await w.get('[data-testid="jira-edit"]').trigger('click')
    await w.get('[data-testid="jira-form"]').trigger('submit')
    await flushPromises()
    expect(w.get('[role="alert"]').text()).toBe('enter the API token again')
    expect(w.find('[data-testid="jira-form"]').exists()).toBe(true)
  })

  it('removes only after a second click', async () => {
    const { w, writes } = await panel([WORK], () => new Response(null, { status: 204 }))
    await w.get('[data-testid="jira-remove"]').trigger('click')
    expect(writes()).toEqual([])
    await w.get('[data-testid="jira-remove-confirm"]').trigger('click')
    await flushPromises()
    expect(writes()).toEqual([['DELETE', '/api/tracker/jira-connections/j1', undefined]])
  })
})
