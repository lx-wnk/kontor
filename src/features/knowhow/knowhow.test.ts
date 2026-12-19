import type { GraphNote } from './knowhow'
import type { NoteRef } from './noteRefs'
import { describe, expect, it } from 'vitest'
import { agentCount, filterNotes, folderChips, linkedNotes, stripFrontmatter, topFolder, usersOf } from './knowhow'

type TestNote = GraphNote & { index: number }

function note(index: number, path: string, mtimeMs: number, extra: Partial<GraphNote> = {}): TestNote {
  const title = path.slice(path.lastIndexOf('/') + 1).replace(/\.md$/, '')
  return { index, path, title, mtimeMs, links: [], backlinks: [], ...extra }
}

const notes = [
  note(0, 'Projects/kontor/Overview.md', 300),
  note(1, 'Lessons/go-vet.md', 500),
  note(2, 'Projects/acp/Overview.md', 100),
  note(3, 'Inbox.md', 200),
]

describe('topFolder', () => {
  it('is the first path segment, none for a note at the vault root', () => {
    expect(topFolder('Projects/kontor/Overview.md')).toBe('Projects')
    expect(topFolder('Inbox.md')).toBeNull()
  })
})

describe('folderChips', () => {
  it('lists All, then each top folder alphabetically with its count', () => {
    expect(folderChips(notes)).toEqual([
      { id: null, label: 'All notes', count: 4 },
      { id: 'Lessons', label: 'Lessons', count: 1 },
      { id: 'Projects', label: 'Projects', count: 2 },
    ])
  })
})

describe('filterNotes', () => {
  it('lists the newest change first', () => {
    expect(filterNotes(notes, null, '').map(n => n.index)).toEqual([1, 0, 3, 2])
  })
  it('keeps one top folder', () => {
    expect(filterNotes(notes, 'Projects', '').map(n => n.index)).toEqual([0, 2])
  })
  it('matches the query against title and path, ignoring case and spaces around it', () => {
    expect(filterNotes(notes, null, '  KONTOR ').map(n => n.index)).toEqual([0])
    expect(filterNotes(notes, 'Lessons', 'overview')).toEqual([])
  })
})

const refs: NoteRef[] = [
  { path: 'a.md', sessionId: 's1', kind: 'read', atMs: 400 },
  { path: 'a.md', sessionId: 's2', kind: 'read', atMs: 300 },
  { path: 'a.md', sessionId: 's1', kind: 'wrote', atMs: 200 },
  { path: 'a.md', sessionId: 's3', kind: 'wrote', atMs: 100 },
]

describe('usersOf', () => {
  it('lists each session once, a write winning over a read, writers first then newest', () => {
    expect(usersOf(refs)).toEqual([
      { sessionId: 's1', kind: 'wrote', atMs: 400 },
      { sessionId: 's3', kind: 'wrote', atMs: 100 },
      { sessionId: 's2', kind: 'read', atMs: 300 },
    ])
  })
  it('counts distinct agents', () => {
    expect(agentCount(refs)).toBe(3)
    expect(agentCount(undefined)).toBe(0)
  })
})

describe('linkedNotes', () => {
  it('joins links and backlinks once each, by title', () => {
    const graph = [
      note(0, 'b.md', 1, { links: [1, 2], backlinks: [2] }),
      note(1, 'c.md', 1, { backlinks: [0] }),
      note(2, 'a.md', 1, { links: [0], backlinks: [0] }),
    ]
    expect(linkedNotes(graph[0], graph).map(n => n.path)).toEqual(['a.md', 'c.md'])
  })
})

describe('stripFrontmatter', () => {
  it('drops a leading YAML block and nothing else', () => {
    expect(stripFrontmatter('---\ntype: lesson\n---\n# Title\n\n---\nrule')).toBe('# Title\n\n---\nrule')
    expect(stripFrontmatter('---\r\na: 1\r\n---\r\nbody')).toBe('body')
    expect(stripFrontmatter('# Plain')).toBe('# Plain')
  })
})
