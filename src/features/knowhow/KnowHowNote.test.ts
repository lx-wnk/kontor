import type { NoteRef } from './noteRefs'
import type { HubNote } from '@/features/hub/composables/useObsidianGraph'
import type { Agent } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'
import { fleetFocusKey } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { useViewState } from '@/composables/useViewState'
import KnowHowNote from './KnowHowNote.vue'

const fetchNote = vi.fn()
const openInObsidian = vi.fn()
const agents = ref<Partial<Agent>[]>([])

vi.mock('./noteRefs', () => ({ fetchNote: (path: string) => fetchNote(path) }))
vi.mock('@/features/hub', () => ({ useObsidianGraph: () => ({ openInObsidian }) }))
vi.mock('@/features/agents', () => ({ useAgents: () => ({ agents }) }))

function note(index: number, path: string, extra: Partial<HubNote> = {}): HubNote {
  return { index, path, title: path.slice(path.lastIndexOf('/') + 1, -3), mtimeMs: Date.now() - 2 * 3600_000, kind: 'note', links: [], backlinks: [], ...extra }
}

const graph = [
  note(0, 'Projects/Overview.md', { links: [1], backlinks: [2] }),
  note(1, 'Decisions/ADR-1.md'),
  note(2, 'Lessons/vet.md'),
]
const refs: NoteRef[] = [
  { path: 'Projects/Overview.md', sessionId: 's-read', kind: 'read', atMs: 2 },
  { path: 'Projects/Overview.md', sessionId: 's-gone-0123456789', kind: 'wrote', atMs: 1 },
]

async function mountNote(props: Partial<{ note: HubNote, notes: HubNote[], refs: NoteRef[] }> = {}) {
  const w = mount(KnowHowNote, { props: { note: graph[0]!, notes: graph, refs, ...props } })
  await flushPromises()
  return w
}

describe('knowHowNote', () => {
  beforeEach(() => {
    fetchNote.mockReset()
    fetchNote.mockResolvedValue({ path: 'Projects/Overview.md', body: '---\ntype: project\n---\n## Ground rules\n\n- bind 127.0.0.1\n\n<img src=x onerror=alert(1)>', mtimeMs: 1 })
    openInObsidian.mockReset()
    agents.value = [{ sessionId: 's-read', projectName: 'kontor', sessionTitle: 'Fix tests', status: 'idle', working: true }]
  })

  it('shows path, age, title and the body rendered safely without its frontmatter', async () => {
    const w = await mountNote()
    expect(fetchNote).toHaveBeenCalledWith('Projects/Overview.md')
    expect(w.get('[data-testid="knowhow-note-path"]').text()).toBe('Projects/Overview.md')
    expect(w.text()).toContain('Updated 2h ago')
    expect(w.get('h2').text()).toBe('Overview')
    const body = w.get('[data-testid="knowhow-note-body"]')
    expect(body.classes()).toContain('markdown-body')
    expect(body.find('h2').text()).toBe('Ground rules')
    expect(body.find('li').text()).toBe('bind 127.0.0.1')
    expect(body.html()).not.toContain('onerror')
    expect(body.text()).not.toContain('type: project')
  })

  it('keeps the body of the newest read when an older read answers last', async () => {
    let answerOld!: (v: unknown) => void
    fetchNote.mockReset()
    fetchNote.mockImplementationOnce(() => new Promise((resolve) => {
      answerOld = resolve
    }))
    fetchNote.mockResolvedValueOnce({ path: 'Projects/Overview.md', body: 'newer body', mtimeMs: 2 })
    const w = await mountNote()
    await w.setProps({ note: { ...graph[0]!, mtimeMs: graph[0]!.mtimeMs + 1000 } })
    await flushPromises()
    answerOld({ path: 'Projects/Overview.md', body: 'older body', mtimeMs: 1 })
    await flushPromises()
    expect(w.get('[data-testid="knowhow-note-body"]').text()).toContain('newer body')
    expect(w.get('[data-testid="knowhow-note-body"]').text()).not.toContain('older body')
  })

  it('says why the body is missing when it cannot be read', async () => {
    fetchNote.mockRejectedValue(new Error('note is not in the vault graph'))
    const w = await mountNote()
    expect(w.get('[data-testid="knowhow-note-body"]').text()).toContain('note is not in the vault graph')
  })

  it('attaches the note to the Kontor session and opens the dock', async () => {
    const dock = useKontorDock()
    dock.hide()
    dock.detach('Projects/Overview.md')
    const w = await mountNote()
    await w.get('[data-testid="knowhow-edit"]').trigger('click')
    expect(dock.context.value).toContainEqual({ kind: 'note', id: 'Projects/Overview.md', label: 'Overview' })
    expect(dock.open.value).toBe(true)
    dock.detach('Projects/Overview.md')
    dock.hide()
  })

  it('opens the note in Obsidian and reports a failure', async () => {
    openInObsidian.mockResolvedValue('obsidian open failed')
    const w = await mountNote()
    await w.get('[data-testid="knowhow-open-obsidian"]').trigger('click')
    await flushPromises()
    expect(openInObsidian).toHaveBeenCalledWith('Projects/Overview.md')
    expect(w.get('[role="status"]').text()).toContain('obsidian open failed')
  })

  it('lists linked notes and opens one', async () => {
    const w = await mountNote()
    const chips = w.findAll('[data-testid="knowhow-linked"]')
    expect(chips.map(c => c.text())).toEqual(['ADR-1', 'vet'])
    await chips[1]!.trigger('click')
    expect(w.emitted('openNote')).toEqual([['Lessons/vet.md']])
  })

  it('lists the agents that used the note, writers first, and opens one in Fleet', async () => {
    const w = await mountNote()
    expect(w.text()).toContain('Used by agents · 2')
    const rows = w.findAll('[data-testid="knowhow-used"]')
    expect(rows.map(r => r.find('.row-open').text())).toEqual(['Session s-gone-0', 'kontor · Fix tests'])
    expect(rows.map(r => r.find('.k-pill').text())).toEqual(['Wrote', 'Read'])
    expect(rows[1]!.text()).toContain('Working')
    await rows[1]!.get('.row-open').trigger('click')
    expect(fleetFocusKey.value).toBe('s-read')
    expect(useViewState().activeView.value).toBe('fleet')
    fleetFocusKey.value = null
  })

  it('says so when no tracked agent used the note', async () => {
    const w = await mountNote({ refs: [] })
    expect(w.find('[data-testid="knowhow-used-empty"]').exists()).toBe(true)
  })
})
