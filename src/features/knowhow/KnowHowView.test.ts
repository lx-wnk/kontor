import type { NoteRef } from './noteRefs'
import type { GraphStatus, HubNote } from '@/features/hub/composables/useObsidianGraph'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { computed, defineComponent, h, ref, shallowRef } from 'vue'
import { noteFocusPath } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { requestPrimary } from '@/composables/primaryAction'
import KnowHowView from './KnowHowView.vue'

const status = ref<GraphStatus>('ready')
const message = ref('')
const notes = shallowRef<HubNote[]>([])
const refresh = vi.fn(async () => {})
const refs = shallowRef<NoteRef[]>([])
const fetchNote = vi.fn()
const searchNotes = vi.fn<(text: string) => Promise<Array<{ path: string, snippet: string }>>>(async () => [])

vi.mock('@/features/hub', () => ({
  useObsidianGraph: () => ({ status, message, notes, refresh, openInObsidian: vi.fn(async () => null) }),
}))
vi.mock('./noteRefs', () => ({
  useNoteRefs: () => ({
    byPath: computed(() => {
      const m = new Map<string, NoteRef[]>()
      for (const r of refs.value) m.set(r.path, [...(m.get(r.path) ?? []), r])
      return m
    }),
  }),
  fetchNote: (path: string) => fetchNote(path),
  searchNotes: (text: string) => searchNotes(text),
}))
const projects = shallowRef<Array<{ id: string, name: string }>>([])
vi.mock('@/composables/useProjects', () => ({ useProjects: () => ({ projects }) }))
vi.mock('./ProjectKnowledge.vue', () => ({
  __esModule: true,
  __isTeleport: false,
  default: defineComponent({ props: { projectId: String }, setup: props => () => h('p', { 'data-testid': 'project' }, props.projectId) }),
}))
vi.mock('@/features/agents', () => ({ useAgents: () => ({ agents: ref([]) }) }))

function note(index: number, path: string, mtimeMs: number): HubNote {
  return { index, path, title: path.slice(path.lastIndexOf('/') + 1, -3), mtimeMs, kind: 'note', links: [], backlinks: [] }
}

function mountView() {
  const openSettings = vi.fn()
  const w = mount(KnowHowView, { global: { provide: { [OPEN_SETTINGS]: openSettings } }, attachTo: document.body })
  return { w, openSettings }
}

const rowTitles = (w: ReturnType<typeof mount>) => w.findAll('[data-testid="knowhow-row"] .row-open').map(b => b.text())

describe('knowHowView', () => {
  beforeEach(() => {
    status.value = 'ready'
    notes.value = [note(0, 'Projects/kontor/Overview.md', 300), note(1, 'Lessons/go-vet.md', 500), note(2, 'Inbox.md', 100)]
    refs.value = [
      { path: 'Lessons/go-vet.md', sessionId: 's1', kind: 'wrote', atMs: 1 },
      { path: 'Lessons/go-vet.md', sessionId: 's2', kind: 'read', atMs: 2 },
      { path: 'Inbox.md', sessionId: 's1', kind: 'read', atMs: 3 },
    ]
    fetchNote.mockReset()
    fetchNote.mockImplementation(async (path: string) => ({ path, body: `# Body of ${path}`, mtimeMs: 1 }))
    noteFocusPath.value = null
  })
  afterEach(() => {
    projects.value = []
    localStorage.clear()
    document.body.innerHTML = ''
  })

  it('shows one notice that opens the Obsidian settings when no vault is configured', async () => {
    status.value = 'unconfigured'
    const { w, openSettings } = mountView()
    expect(w.findAll('.k-notice')).toHaveLength(1)
    expect(w.find('[data-testid="knowhow-list"]').exists()).toBe(false)
    await w.get('[data-testid="knowhow-configure"]').trigger('click')
    expect(openSettings).toHaveBeenCalledWith('obsidian')
    w.unmount()
  })

  it('offers the projects as a source, starts with one when there is no vault, and goes back for a note', async () => {
    projects.value = [{ id: 'p1', name: 'Shop' }, { id: 'p2', name: 'Web' }]
    status.value = 'unconfigured'
    const { w } = mountView()
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(w.get('[data-testid="project"]').text()).toBe('p1')
    expect(w.find('[data-testid="knowhow-unconfigured"]').exists()).toBe(false)
    const source = w.findComponent({ name: 'AppSelect' })
    expect(source.props('options').map((o: { label: string }) => o.label)).toEqual(['Obsidian vault', 'Shop', 'Web'])

    source.vm.$emit('update:modelValue', 'vault')
    await flushPromises()
    expect(w.find('[data-testid="knowhow-unconfigured"]').exists()).toBe(true)

    status.value = 'ready'
    source.vm.$emit('update:modelValue', 'p2')
    await flushPromises()
    expect(w.get('[data-testid="project"]').text()).toBe('p2')
    noteFocusPath.value = 'Inbox.md'
    await flushPromises()
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(w.get('#kh-note-title').text()).toBe('Inbox')
    w.unmount()
  })

  it('lists notes newest first with how many agents used each, and filters by top folder and search', async () => {
    const { w } = mountView()
    expect(refresh).toHaveBeenCalled()
    expect(w.findAll('[data-testid="knowhow-folder"]').map(c => c.text())).toEqual(['All notes3', 'Lessons1', 'Projects1'])
    expect(rowTitles(w)).toEqual(['go-vet', 'Overview', 'Inbox'])
    expect(w.findAll('[data-testid="knowhow-row"]').map(r => r.find('.k-row__aside').text())).toEqual(['2 agents', '0 agents', '1 agent'])

    await w.findAll('[data-testid="knowhow-folder"]')[2]!.trigger('click')
    expect(rowTitles(w)).toEqual(['Overview'])
    expect(w.findAll('[data-testid="knowhow-folder"]')[2]!.attributes('aria-pressed')).toBe('true')

    await w.findAll('[data-testid="knowhow-folder"]')[0]!.trigger('click')
    await w.get('[data-testid="knowhow-search"]').setValue('inbox')
    expect(rowTitles(w)).toEqual(['Inbox'])
    await w.get('[data-testid="knowhow-search"]').setValue('q')
    expect(w.get('[data-testid="knowhow-list"]').text()).toContain('No note matches')
    w.unmount()
  })

  it('opens the newest note by default and the one a row names on click', async () => {
    const { w } = mountView()
    await flushPromises()
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(fetchNote).toHaveBeenLastCalledWith('Lessons/go-vet.md')
    expect(w.get('[data-testid="knowhow-note"]').text()).toContain('Body of Lessons/go-vet.md')

    await w.findAll('[data-testid="knowhow-row"] .row-open')[2]!.trigger('click')
    await flushPromises()
    expect(fetchNote).toHaveBeenLastCalledWith('Inbox.md')
    expect(w.findAll('[data-testid="knowhow-row"] .row-open')[2]!.attributes('aria-current')).toBe('true')
    w.unmount()
  })

  it('shows the note another page asked for, clearing the filters, and consumes the request', async () => {
    const { w } = mountView()
    await w.findAll('[data-testid="knowhow-folder"]')[1]!.trigger('click')
    await w.get('[data-testid="knowhow-search"]').setValue('go')
    noteFocusPath.value = 'Projects/kontor/Overview.md'
    await flushPromises()
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(noteFocusPath.value).toBeNull()
    expect(rowTitles(w)).toEqual(['go-vet', 'Overview', 'Inbox'])
    expect(fetchNote).toHaveBeenLastCalledWith('Projects/kontor/Overview.md')
    w.unmount()
  })

  it('waits for the graph before it honours a requested note', async () => {
    notes.value = []
    noteFocusPath.value = 'Inbox.md'
    const { w } = mountView()
    expect(noteFocusPath.value).toBe('Inbox.md')
    notes.value = [note(0, 'Projects/kontor/Overview.md', 300), note(2, 'Inbox.md', 100)]
    await flushPromises()
    await vi.dynamicImportSettled()
    await flushPromises()
    expect(noteFocusPath.value).toBeNull()
    expect(fetchNote).toHaveBeenLastCalledWith('Inbox.md')
    w.unmount()
  })

  it('makes New note prefill the Kontor session and open the dock', () => {
    const dock = useKontorDock()
    dock.hide()
    const { w } = mountView()
    expect(requestPrimary('knowhow')).toBe(true)
    expect(dock.takePrefill()).toBe('Write a new note in the vault about ')
    expect(dock.open.value).toBe(true)
    w.unmount()
    expect(requestPrimary('knowhow')).toBe(false)
    dock.hide()
  })

  it('finds notes by their text and shows the passage; matches by name come first', async () => {
    vi.useFakeTimers()
    searchNotes.mockResolvedValueOnce([{ path: 'Inbox.md', snippet: 'about the Overview page' }, { path: 'Gone.md', snippet: 'overview' }])
    const { w } = mountView()
    await w.get('[data-testid="knowhow-search"]').setValue('over')
    await w.get('[data-testid="knowhow-search"]').setValue('overview ')
    expect(rowTitles(w)).toEqual(['Overview'])
    expect(w.get('[data-testid="knowhow-search-status"]').text()).toContain('Searching')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(searchNotes.mock.calls).toEqual([['overview']])
    expect(rowTitles(w)).toEqual(['Overview', 'Inbox'])
    expect(w.get('[data-testid="knowhow-snippet"] mark').text()).toBe('Overview')
    expect(w.get('[data-testid="knowhow-search-status"]').text()).toBe('')

    searchNotes.mockRejectedValueOnce(new Error('down'))
    await w.get('[data-testid="knowhow-search"]').setValue('inbox')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(rowTitles(w)).toEqual(['Inbox'])
    expect(w.get('[data-testid="knowhow-search-status"]').text()).toContain('could not be searched')
    await w.get('[data-testid="knowhow-search"]').setValue('nothing like it')
    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(w.get('[data-testid="knowhow-list"]').text()).toContain('No note matches')
    w.unmount()
    vi.useRealTimers()
  })
})
