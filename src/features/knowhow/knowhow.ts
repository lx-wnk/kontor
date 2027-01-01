import type { NoteRef } from './noteRefs'

/** The fields this page reads of a vault graph note (useObsidianGraph's notes). */
export interface GraphNote {
  path: string
  title: string
  mtimeMs: number
  links: number[]
  backlinks: number[]
}

export interface FolderChip {
  /** null is all of them. */
  id: string | null
  label: string
  count: number
}

export interface NoteUser {
  sessionId: string
  kind: NoteRef['kind']
  atMs: number
}

export function topFolder(path: string): string | null {
  const slash = path.indexOf('/')
  return slash === -1 ? null : path.slice(0, slash)
}

export function folderChips(notes: readonly { path: string }[], all = 'All notes'): FolderChip[] {
  const counts = new Map<string, number>()
  for (const n of notes) {
    const folder = topFolder(n.path)
    if (folder)
      counts.set(folder, (counts.get(folder) ?? 0) + 1)
  }
  const folders = [...counts].sort(([a], [b]) => a.localeCompare(b)).map(([id, count]) => ({ id, label: id, count }))
  return [{ id: null, label: all, count: notes.length }, ...folders]
}

/** Notes whose title or path matches come first, then those in `inText`, which the server found by their text. */
export function filterNotes<N extends GraphNote>(notes: readonly N[], folder: string | null, query: string, inText?: ReadonlyMap<string, string>): N[] {
  const q = query.trim().toLowerCase()
  const named = (n: N) => !q || n.title.toLowerCase().includes(q) || n.path.toLowerCase().includes(q)
  return notes
    .filter(n => (folder === null || topFolder(n.path) === folder) && (named(n) || inText?.has(n.path)))
    .sort((a, b) => Number(named(b)) - Number(named(a)) || b.mtimeMs - a.mtimeMs)
}

/** One entry per session: a write wins over a read; writers first, then newest. */
export function usersOf(refs: readonly NoteRef[] | undefined): NoteUser[] {
  const bySession = new Map<string, NoteUser>()
  for (const r of refs ?? []) {
    const seen = bySession.get(r.sessionId)
    if (!seen)
      bySession.set(r.sessionId, { sessionId: r.sessionId, kind: r.kind, atMs: r.atMs })
    else
      bySession.set(r.sessionId, { sessionId: r.sessionId, kind: seen.kind === 'wrote' ? 'wrote' : r.kind, atMs: Math.max(seen.atMs, r.atMs) })
  }
  return [...bySession.values()].sort((a, b) => a.kind === b.kind ? b.atMs - a.atMs : a.kind === 'wrote' ? -1 : 1)
}

export function agentCount(refs: readonly NoteRef[] | undefined): number {
  return new Set((refs ?? []).map(r => r.sessionId)).size
}

/** The notes this one links to or is linked from, once each, by title. */
export function linkedNotes<N extends GraphNote>(note: GraphNote, notes: readonly N[]): N[] {
  return [...new Set([...note.links, ...note.backlinks])]
    .map(i => notes[i])
    .filter((n): n is N => !!n && n !== note)
    .sort((a, b) => a.title.localeCompare(b.title))
}

const FRONTMATTER_RE = /^---\r?\n[\s\S]*?\r?\n---(?:\r?\n|$)/

/** Obsidian frontmatter is metadata, not body text. */
export function stripFrontmatter(body: string): string {
  return body.replace(FRONTMATTER_RE, '')
}
