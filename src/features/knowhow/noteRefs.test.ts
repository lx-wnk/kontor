import type { NoteRef } from './noteRefs'
import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'

const fetchMock = vi.fn()

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

async function fresh() {
  vi.resetModules()
  return import('./noteRefs')
}

const refs: NoteRef[] = [
  { path: 'a.md', sessionId: 's1', kind: 'read', atMs: 100 },
  { path: 'b.md', sessionId: 's1', kind: 'wrote', atMs: 300 },
  { path: 'a.md', sessionId: 's2', kind: 'wrote', atMs: 200 },
]

describe('noteRefs', () => {
  beforeEach(() => {
    fetchMock.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('fetches the references', async () => {
    fetchMock.mockResolvedValueOnce(json({ configured: true, refs }))
    const { fetchNoteRefs } = await fresh()
    expect(await fetchNoteRefs()).toEqual({ configured: true, refs })
    expect(fetchMock).toHaveBeenCalledWith('/api/obsidian/references', undefined)
  })

  it.each([
    ['a server without the route', () => json({ error: 'not found' }, 404)],
    ['an unconfigured vault', () => json({ configured: false })],
  ])('reads %s as unconfigured with no references', async (_, res) => {
    fetchMock.mockResolvedValueOnce(res())
    const { fetchNoteRefs } = await fresh()
    expect(await fetchNoteRefs()).toEqual({ configured: false, refs: [] })
  })

  it('throws the server\'s reason on any other failure', async () => {
    fetchMock.mockResolvedValueOnce(json({ error: 'memory.read denied' }, 403))
    const { fetchNoteRefs } = await fresh()
    await expect(fetchNoteRefs()).rejects.toThrow('memory.read denied')
  })

  it('fetches one note by its encoded path', async () => {
    const note = { path: 'Projects/a b.md', body: '# A', mtimeMs: 5 }
    fetchMock.mockResolvedValueOnce(json(note))
    const { fetchNote } = await fresh()
    expect(await fetchNote('Projects/a b.md')).toEqual(note)
    expect(fetchMock).toHaveBeenCalledWith('/api/obsidian/note?path=Projects%2Fa%20b.md', undefined)
  })

  it('throws when a note cannot be read', async () => {
    fetchMock.mockResolvedValueOnce(json({ error: 'not a vault note' }, 400))
    const { fetchNote } = await fresh()
    await expect(fetchNote('../x')).rejects.toThrow('not a vault note')
  })

  it('indexes references by path and by session, newest first, and refetches on focus at most once a minute while used', async () => {
    vi.useFakeTimers()
    fetchMock.mockImplementation(async () => json({ configured: true, refs }))
    const { useNoteRefs } = await fresh()
    let state!: ReturnType<typeof useNoteRefs>
    const Host = defineComponent({
      setup() {
        state = useNoteRefs()
        return () => h('div')
      },
    })
    const a = mount(Host)
    const b = mount(Host)
    await vi.waitFor(() => expect(state.configured.value).toBe(true))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(state.byPath.value.get('a.md')!.map(r => r.sessionId)).toEqual(['s2', 's1'])
    expect(state.bySession.value.get('s1')!.map(r => r.path)).toEqual(['b.md', 'a.md'])

    // Every request books a memory.read use: no timer, only focus or a visible tab, once a minute.
    await vi.advanceTimersByTimeAsync(120_000)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    window.dispatchEvent(new Event('focus'))
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    window.dispatchEvent(new Event('focus'))
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(30_000)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(30_000)
    document.dispatchEvent(new Event('visibilitychange'))
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock).toHaveBeenCalledTimes(3)

    a.unmount()
    b.unmount()
    await vi.advanceTimersByTimeAsync(60_000)
    window.dispatchEvent(new Event('focus'))
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock).toHaveBeenCalledTimes(3)

    // A later mount fetches again only once the last fetch is a minute old.
    const c = mount(Host)
    await vi.advanceTimersByTimeAsync(0)
    expect(fetchMock).toHaveBeenCalledTimes(4)
    c.unmount()
    mount(Host).unmount()
    expect(fetchMock).toHaveBeenCalledTimes(4)
  })

  it('keeps the last good references and reports the error when a poll fails', async () => {
    fetchMock.mockResolvedValueOnce(json({ configured: true, refs }))
    const { useNoteRefs } = await fresh()
    let state!: ReturnType<typeof useNoteRefs>
    const w = mount(defineComponent({
      setup() {
        state = useNoteRefs()
        return () => h('div')
      },
    }))
    await vi.waitFor(() => expect(state.refs.value).toHaveLength(3))
    fetchMock.mockResolvedValueOnce(json({ error: 'boom' }, 500))
    await state.refresh()
    expect(state.error.value).toBe('boom')
    expect(state.refs.value).toHaveLength(3)
    w.unmount()
  })
})
