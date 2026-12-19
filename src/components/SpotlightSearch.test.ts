import type { GraphStatus, HubNote } from '@/features/hub/composables/useObsidianGraph'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ref, shallowRef } from 'vue'
import { noteFocusPath } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { DEFAULT_LAYOUT, useWorkspace } from '@/features/workspace'
import SpotlightSearch from './SpotlightSearch.vue'

const activeView = ref('fleet')
let searchBody: unknown = { tasks: [], agents: [] }

const showSetup = vi.fn()
vi.mock('@/composables/useOnboarding', () => ({ useOnboarding: () => ({ show: showSetup }) }))
vi.mock('@/composables/useViewState', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/composables/useViewState')>()
  return { ...actual, useViewState: () => ({ activeView }) }
})

const graphStatus = ref<GraphStatus>('idle')
const graphNotes = shallowRef<HubNote[]>([])
const recentNotesSpy = vi.fn((count: number) => [...graphNotes.value].sort((a, b) => b.mtimeMs - a.mtimeMs).slice(0, count))
vi.mock('@/features/hub', () => ({
  useObsidianGraph: () => ({ status: graphStatus, notes: graphNotes, recentNotes: (c: number) => recentNotesSpy(c) }),
}))

const dock = useKontorDock()
const openSettings = vi.fn()

function mountSpotlight() {
  return mount(SpotlightSearch, { attachTo: document.body, global: { provide: { [OPEN_SETTINGS]: openSettings } } })
}

const mockFetch = vi.fn(async () => ({
  ok: true,
  json: async () => searchBody,
}))

// The query watcher debounces by 200 ms before it searches, so a test that
// types has to let that elapse or it asserts against the pre-search state.
const DEBOUNCE_MS = 200

async function openSpotlight(text: string) {
  const wrapper = mountSpotlight()
  window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true }))
  await flushPromises()
  const input = document.querySelector<HTMLInputElement>('input[placeholder]')!
  input.value = text
  input.dispatchEvent(new Event('input'))
  await new Promise(resolve => setTimeout(resolve, DEBOUNCE_MS + 50))
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  vi.stubGlobal('fetch', mockFetch)
  searchBody = { tasks: [], agents: [] }
  activeView.value = 'fleet'
  graphStatus.value = 'idle'
  graphNotes.value = []
  recentNotesSpy.mockClear()
  showSetup.mockClear()
  openSettings.mockClear()
  dock.hide()
  dock.takeQueued()
})

afterEach(() => {
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
  useWorkspace().layout.value = DEFAULT_LAYOUT
})

describe('spotlightSearch', () => {
  it('is hidden by default', () => {
    mount(SpotlightSearch)
    expect(document.querySelector('input[placeholder]')).toBeNull()
  })

  it('opens on Cmd+K', async () => {
    const wrapper = mountSpotlight()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true }))
    await wrapper.vm.$nextTick()
    expect(document.querySelector('input[placeholder]')).not.toBeNull()
    wrapper.unmount()
  })

  it('closes on Escape', async () => {
    const wrapper = mountSpotlight()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true }))
    await wrapper.vm.$nextTick()
    expect(document.querySelector('input[placeholder]')).not.toBeNull()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await wrapper.vm.$nextTick()
    expect(document.querySelector('input[placeholder]')).toBeNull()
    wrapper.unmount()
  })

  it('emits navigateTask on Enter when task selected', async () => {
    mockFetch.mockResolvedValueOnce({
      ok: true,
      json: async () => ({
        tasks: [{ id: 't1', title: 'Test Task', currentStage: 'implementation', slug: 'test-task', description: null, cwd: '/', worktreePath: null, sourceBranch: null, targetBranch: null, parentTaskId: null, maxIterations: 3, tokenBudget: null, costBudgetCents: null, createdAt: '', updatedAt: '', metadata: null, silverBullet: false, priority: 'medium', userId: null }],
        agents: [],
      }),
    })
    const wrapper = mountSpotlight()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true }))
    await wrapper.vm.$nextTick()
    // The input lives inside a Teleport; set the reactive query directly on the vm
    const vm = wrapper.vm as unknown as { query: string }
    vm.query = 'test'
    await new Promise(resolve => setTimeout(resolve, 300))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await wrapper.vm.$nextTick()
    expect(wrapper.emitted('navigateTask')).toBeTruthy()
    wrapper.unmount()
  })
})

describe('spotlightSearch commands and hand-off', () => {
  it('offers a navigation command for a matching view and runs it', async () => {
    const wrapper = await openSpotlight('pipeline')
    const option = document.querySelector('[data-testid="spotlight-command-view:pipeline"]')
    expect(option).not.toBeNull()
    ;(option as HTMLElement).click()
    await flushPromises()
    expect(activeView.value).toBe('pipeline')
    wrapper.unmount()
  })

  it('names the views by their titles', async () => {
    const wrapper = await openSpotlight('know')
    expect(document.querySelector('[data-testid="spotlight-command-view:knowhow"]')?.textContent).toContain('Go to Know-how')
    wrapper.unmount()
  })

  it('opens from a caller as well as from the keyboard', async () => {
    const wrapper = mountSpotlight()
    ;(wrapper.vm as unknown as { open: () => void }).open()
    await flushPromises()
    // The dialog's own panel focus must not leave the field without focus.
    expect(document.activeElement).toBe(document.querySelector('input[placeholder]'))
    wrapper.unmount()
  })

  it('offers a navigation command for every page, the zentrale page as the Ops board', async () => {
    const { layout } = useWorkspace()
    layout.value = { version: 1, pages: [...DEFAULT_LAYOUT.pages, { id: 'p-a', title: 'Morning', tiles: [] }] }
    const wrapper = await openSpotlight('go to')
    expect(document.querySelector('[data-testid="spotlight-command-view:page:zentrale"]')?.textContent).toContain('Go to Ops board')
    const option = document.querySelector('[data-testid="spotlight-command-view:page:p-a"]')
    expect(option?.textContent).toContain('Go to Morning')
    ;(option as HTMLElement).click()
    await flushPromises()
    expect(activeView.value).toBe('page:p-a')
    wrapper.unmount()
  })

  // Text that matched nothing goes to the Kontor session dock, which sends it once open; never to the backlog.
  it('hands free text that matched nothing to the dock and opens it', async () => {
    const wrapper = await openSpotlight('plan phase 4 of the dashboard')
    expect(document.querySelector('[data-testid="spotlight-kontor"]')?.textContent).toContain('Kontor')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()
    expect(dock.takeQueued()).toEqual(['plan phase 4 of the dashboard'])
    expect(dock.open.value).toBe(true)
    expect(activeView.value).toBe('fleet')
    expect(document.querySelector('input[placeholder]')).toBeNull()
    wrapper.unmount()
  })

  // A search hit and a hand-off are mutually exclusive.
  it('does not hand off when the search found a result', async () => {
    searchBody = { tasks: [{ id: 'x1', title: 'existing', currentStage: 'ready' }], agents: [] }
    const wrapper = await openSpotlight('existing')
    expect(document.querySelector('[data-testid="spotlight-kontor"]')).toBeNull()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()
    expect(dock.takeQueued()).toEqual([])
    wrapper.unmount()
  })
})

describe('spotlightSearch palette', () => {
  const labels = (group: string) => [...document.querySelectorAll('#spotlight-listbox > *')]
    .reduce<{ group: string, out: string[] }>((acc, el) => {
      if (el.getAttribute('role') === 'presentation')
        acc.group = el.textContent!.trim()
      else if (acc.group === group)
        acc.out.push(el.querySelector('.truncate')!.textContent!.trim())
      return acc
    }, { group: '', out: [] })
    .out

  it('lists pages and actions, grouped, before anything is typed', async () => {
    const wrapper = await openSpotlight('')
    expect(labels('Pages').slice(0, 3)).toEqual(['Go to Zentrale', 'Go to Fleet', 'Go to Know-how'])
    expect(labels('Actions')).toEqual(['New agent', 'Open Kontor session', 'Open settings', 'Run setup again'])
    wrapper.unmount()
  })

  it('filters as you type', async () => {
    const wrapper = await openSpotlight('setup')
    expect(labels('Pages')).toEqual([])
    expect(labels('Actions')).toEqual(['Run setup again'])
    wrapper.unmount()
  })

  it('moves with the arrow keys and runs the selected entry on Enter', async () => {
    const wrapper = await openSpotlight('go to')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown' }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown' }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp' }))
    await flushPromises()
    expect(document.querySelector('[aria-selected="true"]')?.textContent).toContain('Go to Fleet')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()
    expect(activeView.value).toBe('fleet')
    wrapper.unmount()
  })

  it.each([
    ['action:kontor', () => expect(dock.open.value).toBe(true)],
    ['action:settings', () => expect(openSettings).toHaveBeenCalledOnce()],
    ['action:setup', () => expect(showSetup).toHaveBeenCalledOnce()],
  ])('runs %s', async (id, check) => {
    const wrapper = await openSpotlight('')
    ;(document.querySelector(`[data-testid="spotlight-command-${id}"]`) as HTMLElement).click()
    await flushPromises()
    check()
    expect(document.querySelector('input[placeholder]')).toBeNull()
    wrapper.unmount()
  })

  it('asks App for a new agent', async () => {
    const wrapper = await openSpotlight('new agent')
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }))
    await flushPromises()
    expect(wrapper.emitted('newAgent')).toHaveLength(1)
    wrapper.unmount()
  })
})

describe('spotlightSearch notes', () => {
  beforeEach(() => {
    graphStatus.value = 'ready'
    graphNotes.value = [
      { index: 0, path: 'alpha/One.md', title: 'One', mtimeMs: 1000, kind: 'note', links: [], backlinks: [] },
      { index: 1, path: 'Two.md', title: 'Two', mtimeMs: 2000, kind: 'note', links: [], backlinks: [] },
    ]
  })

  it('offers a note entry for a matching title, with its folder as the hint, and opens it in Know-how', async () => {
    const wrapper = await openSpotlight('one')
    const option = document.querySelector('[data-testid="spotlight-note:alpha/One.md"]')
    expect(option?.textContent).toContain('One')
    expect(option?.textContent).toContain('alpha')
    ;(option as HTMLElement).click()
    await flushPromises()
    expect(noteFocusPath.value).toBe('alpha/One.md')
    expect(activeView.value).toBe('knowhow')
    wrapper.unmount()
  })

  it('offers no note entries while the vault is not ready', async () => {
    graphStatus.value = 'unconfigured'
    const wrapper = await openSpotlight('one')
    expect(document.querySelector('[data-testid^="spotlight-note:"]')).toBeNull()
    wrapper.unmount()
  })

  it('caps the notes fed to the matcher at the 2,000 most recent', async () => {
    const wrapper = await openSpotlight('one')
    expect(recentNotesSpy).toHaveBeenCalledWith(2000)
    wrapper.unmount()
  })
})
