import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import ProjectKnowledge from './ProjectKnowledge.vue'

vi.mock('@/composables/useServerConfig', () => ({ useServerConfig: () => ({ homedir: ref('/home/u') }) }))

const states = [
  { id: '', branch: 'main', path: '/home/u/shop' },
  { id: 'refs/heads/feat/a', branch: 'feat/a' },
]
const report = { path: 'outputs/report.json', size: 1, version: 'r1', modifiedMs: 100, untracked: true }
let trees: Record<string, { path: string, size: number, version: string, modifiedMs?: number, untracked?: boolean }[]>
let texts: Record<string, string>
const requests: string[] = []
/** Answers held back until the test lets them go, by state. */
let held: Record<string, Promise<void>>

beforeEach(() => {
  vi.useFakeTimers()
  requests.length = 0
  held = {}
  trees = {
    '': [{ path: 'docs/plan.md', size: 1, version: 'v1', modifiedMs: 200 }, report],
    'refs/heads/feat/a': [{ path: 'docs/plan.md', size: 1, version: 'v2' }, { path: 'docs/new.md', size: 1, version: 'n1' }, report],
  }
  texts = { v1: '# Main plan\n\n[new](new.md) [out](https://example.org)', v2: '# Branch plan\n\n[new](./new.md)', n1: 'New text', r1: '{"<b>": 1}' }
  vi.stubGlobal('fetch', vi.fn(async (input: string) => {
    const url = new URL(input, 'http://x')
    requests.push(url.pathname + url.search)
    const state = url.searchParams.get('state')!
    await held[state]
    const files = trees[state]
    const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
    if (!files)
      return json({ error: 'this branch or worktree does not exist any more' }, 404)
    if (url.pathname.endsWith('/file'))
      return json({ body: texts[files.find(f => f.path === url.searchParams.get('path'))!.version] })
    if (url.pathname.endsWith('/search'))
      return json({ hits: [{ path: 'outputs/report.json', snippet: 'a hit' }], truncated: url.searchParams.get('q') === 'many' })
    return json({ folders: [{ id: 'f1', projectId: 'p1', path: '/home/u/shop', isDefault: true }], folderId: 'f1', states: states.filter(s => trees[s.id]), files, truncated: false })
  }))
})
afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

async function show() {
  const w = mount(ProjectKnowledge, { props: { projectId: 'p1' }, attachTo: document.body })
  await flushPromises()
  return w
}
const titles = (w: Awaited<ReturnType<typeof show>>) => w.findAll('[data-testid="knowhow-row"] .row-open').map(b => b.text())
const text = (w: Awaited<ReturnType<typeof show>>) => w.get('[data-testid="knowledge-body"]').text()
async function pick(w: Awaited<ReturnType<typeof show>>, state: string) {
  w.findComponent({ name: 'AppSelect' }).vm.$emit('update:modelValue', state)
  await flushPromises()
}

it('shows the documents of the branch that is picked', async () => {
  const w = await show()
  expect(titles(w)).toEqual(['plan.md', 'report.json'])
  expect(text(w)).toContain('Main plan')
  expect(w.findAll('.k-pill').map(p => p.text())).toEqual(['Not in git'])

  await pick(w, 'refs/heads/feat/a')
  expect(titles(w)).toEqual(['report.json', 'plan.md', 'new.md'])
  await w.findAll('.row-open')[1].trigger('click')
  await flushPromises()
  expect(text(w)).toContain('Branch plan')
  w.unmount()
})

it('reads a changed document again on its own', async () => {
  const w = await show()
  texts.v3 = '# Edited plan'
  trees[''] = [{ path: 'docs/plan.md', size: 1, version: 'v3', modifiedMs: 300 }, report]
  await vi.advanceTimersByTimeAsync(30_000)
  await flushPromises()
  expect(text(w)).toContain('Edited plan')
  w.unmount()
})

it('goes back to the project folder when the branch is gone', async () => {
  const w = await show()
  await pick(w, 'refs/heads/feat/a')
  delete trees['refs/heads/feat/a']
  await vi.advanceTimersByTimeAsync(30_000)
  await flushPromises()
  expect(w.get('[data-testid="knowledge-notice"]').text()).toContain('feat/a is not there any more')
  expect(titles(w)).toEqual(['plan.md', 'report.json'])
  w.unmount()
})

it('ignores the late answer of a branch left since', async () => {
  const w = await show()
  let release = () => {}
  held['refs/heads/feat/a'] = new Promise(resolve => release = resolve)
  await pick(w, 'refs/heads/feat/a')
  await pick(w, '')
  release()
  await flushPromises()
  expect(titles(w)).toEqual(['plan.md', 'report.json'])
  w.unmount()
})

it('follows a link to another document and shows other files as plain text', async () => {
  const w = await show()
  await w.get('[data-testid="knowledge-body"] a').trigger('click')
  expect(w.text()).toContain('new.md is not among the documents')
  await pick(w, 'refs/heads/feat/a')
  await w.findAll('.row-open')[1].trigger('click')
  await flushPromises()
  await w.get('[data-testid="knowledge-body"] a').trigger('click')
  await flushPromises()
  expect(w.get('#kh-doc-title').text()).toBe('new.md')
  await w.findAll('.row-open')[0].trigger('click')
  await flushPromises()
  expect(text(w)).toBe('{"<b>": 1}')
  w.unmount()
})

it('searches the branch it shows, and again when it changes', async () => {
  const w = await show()
  await w.get('[data-testid="knowhow-search"]').setValue('hit')
  await vi.advanceTimersByTimeAsync(300)
  await flushPromises()
  expect(titles(w)).toEqual(['report.json'])
  expect(w.get('[data-testid="knowhow-snippet"]').text()).toBe('a hit')
  await pick(w, 'refs/heads/feat/a')
  await vi.advanceTimersByTimeAsync(300)
  expect(requests.filter(r => r.includes('/search')).map(r => new URL(r, 'http://x').searchParams.get('state'))).toEqual(['', 'refs/heads/feat/a'])
  w.unmount()
})

it('says when a search left documents out', async () => {
  const w = await show()
  const cut = () => w.find('[data-testid="knowledge-cut"]').exists()
  await w.get('input').setValue('many')
  await vi.advanceTimersByTimeAsync(300)
  await flushPromises()
  expect(cut()).toBe(true)
  await w.get('input').setValue('few')
  expect(cut()).toBe(false)
  await vi.advanceTimersByTimeAsync(300)
  await flushPromises()
  expect(cut()).toBe(false)
  w.unmount()
})
