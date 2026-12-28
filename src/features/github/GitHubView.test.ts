import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { OPEN_SETTINGS } from '@/composables/openTask'
import GitHubView from './GitHubView.vue'
import { resetGitHubInbox } from './useGitHubInbox'

let exclude = ''
const writes: string[] = []
const all = { repos: [
  { repo: 'noisy/app', pullRequests: [{ number: 1, title: 'Noisy PR', author: 'x', url: 'https://github.com/noisy/app/pull/1', draft: false, updatedAt: '2026-12-19T10:00:00Z', involvement: ['review_requested'], reviewState: 'review_required' }] },
  { repo: 'mine/app', pullRequests: [{ number: 2, title: 'Mine PR', author: 'me', url: 'u', draft: false, updatedAt: '2026-12-18T10:00:00Z', involvement: ['author'], reviewState: 'approved', checks: { state: 'failure', passed: 0, failed: 1, total: 1, url: '' } }] },
] }

function fakeFetch(url: string, init?: RequestInit) {
  if (url === '/api/settings')
    return Promise.resolve(new Response(JSON.stringify([{ key: 'github.exclude', type: 'string', value: exclude, default: '', apply: 'live', category: 'github' }])))
  if (url === '/api/settings/github.exclude') {
    exclude = JSON.parse(init!.body as string).value
    writes.push(exclude)
    return Promise.resolve(new Response(JSON.stringify({ key: 'github.exclude', value: exclude, applied: 'live' })))
  }
  // The server applies github.exclude live on each summary request.
  const skip = exclude.split(',').map(s => s.trim())
  return Promise.resolve(new Response(JSON.stringify({ repos: all.repos.filter(r => !skip.includes(r.repo)) })))
}

describe('gitHubView', () => {
  beforeEach(() => {
    exclude = 'old/one'
    writes.length = 0
    localStorage.clear()
    resetGitHubInbox()
    vi.stubGlobal('fetch', vi.fn(fakeFetch))
  })

  async function mountView(openSettings = vi.fn()) {
    const w = mount(GitHubView, { global: { provide: { [OPEN_SETTINGS as symbol]: openSettings } } })
    await flushPromises()
    return w
  }

  it('shows head counts, the review pill and opens Settings on Manage', async () => {
    const openSettings = vi.fn()
    const w = await mountView(openSettings)
    expect(w.get('[data-testid="github-tracked"]').text()).toBe('2')
    expect(w.get('[data-testid="github-excluded"]').text()).toBe('1')
    expect(w.get('[data-testid="github-review"]').text()).toBe('Review requested')
    await w.get('[data-testid="github-chip-mine"]').trigger('click')
    expect(w.get('[data-testid="github-ci"]').text()).toBe('Failing')
    expect(w.get('[data-testid="github-review"]').text()).toBe('Approved')
    await w.get('[data-testid="github-manage"]').trigger('click')
    expect(openSettings).toHaveBeenCalledWith('github')
  })

  it('excludes a repository live and Undo restores the previous list exactly', async () => {
    const w = await mountView()
    await w.get('[data-testid="github-row-menu"]').trigger('click')
    await w.get('[data-testid="github-row-exclude"]').trigger('click')
    await flushPromises()
    expect(writes).toEqual(['old/one, noisy/app'])
    expect(w.text()).not.toContain('Noisy PR')
    expect(w.get('[data-testid="github-undo-bar"]').text()).toContain('Excluded noisy/app. 1 row hidden.')

    await w.get('[data-testid="github-undo"]').trigger('click')
    await flushPromises()
    expect(writes).toEqual(['old/one, noisy/app', 'old/one'])
    expect(exclude).toBe('old/one')
    expect(w.text()).toContain('Noisy PR')
    expect(w.find('[data-testid="github-undo-bar"]').exists()).toBe(false)
  })

  it('opens with one summary request, even when the page and the store both ask', async () => {
    await mountView()
    const summaryCalls = vi.mocked(fetch).mock.calls.filter(c => String(c[0]).startsWith('/api/github/summary'))
    expect(summaryCalls).toHaveLength(1)
  })

  it('defaults to updated-newest sort order', async () => {
    const w = await mountView()
    await w.get('[data-testid="github-chip-all"]').trigger('click')
    const rows = w.findAll('li.gh-row')
    expect(rows[0].text()).toContain('Noisy PR')
    expect(rows[1].text()).toContain('Mine PR')
  })

  it('persists sort order to localStorage', async () => {
    const w = await mountView()
    // The AppSelect v-model updates sortOrder which persists via watch
    expect(localStorage.getItem('github.sort')).toBeNull()
    // Simulate changing sort by directly accessing the component
    const select = w.findComponent({ name: 'AppSelect' })
    select.vm.$emit('update:modelValue', 'updated-asc')
    await flushPromises()
    expect(localStorage.getItem('github.sort')).toBe('updated-asc')
  })

  it('persists grouped toggle to localStorage', async () => {
    const w = await mountView()
    expect(localStorage.getItem('github.grouped')).toBeNull()
    await w.get('[data-testid="github-group-toggle"]').trigger('click')
    expect(localStorage.getItem('github.grouped')).toBe('true')
  })

  it('shows group headings when grouped is on', async () => {
    const w = await mountView()
    await w.get('[data-testid="github-chip-all"]').trigger('click')
    expect(w.findAll('[data-testid="github-group-heading"]')).toHaveLength(0)
    await w.get('[data-testid="github-group-toggle"]').trigger('click')
    expect(w.findAll('[data-testid="github-group-heading"]').length).toBeGreaterThan(0)
  })

  it('removes group headings when grouped is toggled off', async () => {
    const w = await mountView()
    await w.get('[data-testid="github-chip-all"]').trigger('click')
    await w.get('[data-testid="github-group-toggle"]').trigger('click')
    expect(w.findAll('[data-testid="github-group-heading"]').length).toBeGreaterThan(0)
    await w.get('[data-testid="github-group-toggle"]').trigger('click')
    expect(w.findAll('[data-testid="github-group-heading"]')).toHaveLength(0)
  })

  it('restores the stored sort order', async () => {
    localStorage.setItem('github.sort', 'updated-asc')
    const w = await mountView()
    await w.get('[data-testid="github-chip-all"]').trigger('click')
    const rows = w.findAll('li.gh-row')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('Mine PR')
    expect(rows[1].text()).toContain('Noisy PR')
  })

  it('restores the stored grouping', async () => {
    localStorage.setItem('github.grouped', 'true')
    const w = await mountView()
    await w.get('[data-testid="github-chip-all"]').trigger('click')
    expect(w.findAll('[data-testid="github-group-heading"]').map(h => h.text())).toEqual(['noisy/app', 'mine/app'])
  })

  it('falls back to updated-newest and ungrouped for invalid localStorage values', async () => {
    localStorage.setItem('github.sort', 'invalid-sort')
    localStorage.setItem('github.grouped', 'invalid')
    const w = await mountView()
    await w.get('[data-testid="github-chip-all"]').trigger('click')
    // The fixture already arrives newest first, so the row order alone proves nothing.
    expect(w.findComponent({ name: 'AppSelect' }).props('modelValue')).toBe('updated-desc')
    const rows = w.findAll('li.gh-row')
    expect(rows[0].text()).toContain('Noisy PR')
    expect(rows[1].text()).toContain('Mine PR')
    expect(w.findAll('[data-testid="github-group-heading"]')).toHaveLength(0)
  })

  it('keeps the first Undo when a second exclude follows, and keeps the bar when restoring fails', async () => {
    const w = await mountView()
    // the first exclude removes noisy/app; the remaining row is mine/app (via All)
    await w.get('[data-testid="github-row-menu"]').trigger('click')
    await w.get('[data-testid="github-row-exclude"]').trigger('click')
    await flushPromises()
    await w.get('[data-testid="github-chip-all"]').trigger('click')
    await w.get('[data-testid="github-row-menu"]').trigger('click')
    await w.get('[data-testid="github-row-exclude"]').trigger('click')
    await flushPromises()
    expect(writes).toEqual(['old/one, noisy/app', 'old/one, noisy/app, mine/app'])

    vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))))
    await w.get('[data-testid="github-undo"]').trigger('click')
    await flushPromises()
    expect(w.find('[data-testid="github-undo-bar"]').exists()).toBe(true)
    expect(w.find('[data-testid="github-action-error"]').exists()).toBe(true)

    vi.stubGlobal('fetch', vi.fn(fakeFetch))
    await w.get('[data-testid="github-undo"]').trigger('click')
    await flushPromises()
    expect(exclude).toBe('old/one, noisy/app')
    expect(w.get('[data-testid="github-undo-bar"]').text()).toContain('Excluded noisy/app')
    await w.get('[data-testid="github-undo"]').trigger('click')
    await flushPromises()
    expect(exclude).toBe('old/one')
  })
})
