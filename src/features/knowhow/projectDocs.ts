import type { ProjectFolder } from '@/types'
import { readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'

// Mirrors knowledgeView in server/internal/api/projects/knowledge_routes.go and State, File
// and Hit in server/internal/knowledge; Go cannot share these types, keep them in step by hand.
export interface KnowledgeState {
  /** '' is the project folder as it is on disk. */
  id: string
  branch: string
  /** Where it is checked out. */
  path?: string
  /** A branch as the last fetch saw it. */
  remote?: boolean
}

export interface KnowledgeFile {
  path: string
  size: number
  /** Changes whenever the content does. */
  version: string
  modifiedMs?: number
  /** Not in git, so the same on every branch. */
  untracked?: boolean
}

export interface ProjectKnowledge {
  folders: ProjectFolder[]
  folderId: string
  states: KnowledgeState[]
  files: KnowledgeFile[]
  truncated: boolean
}

/** Which folder of a project, and which state of it. */
export interface KnowledgePlace { projectId: string, folder: string, state: string }

/** The branch, worktree, folder or document is gone. */
export class KnowledgeGoneError extends Error {}

async function get<T>(place: KnowledgePlace, route: string, query: Record<string, string> = {}): Promise<T> {
  const params = new URLSearchParams({ folder: place.folder, state: place.state, ...query })
  const res = await fetchWithRateLimitRetry(`/api/projects/${place.projectId}/knowledge${route}?${params}`)
  if (!res.ok) {
    const message = await readErrorMessage(res, `HTTP ${res.status}`)
    throw res.status === 404 ? new KnowledgeGoneError(message) : new Error(message)
  }
  return await res.json() as T
}

export function fetchProjectKnowledge(place: KnowledgePlace): Promise<ProjectKnowledge> {
  return get(place, '')
}

export async function fetchKnowledgeFile(place: KnowledgePlace, path: string): Promise<string> {
  return (await get<{ body: string }>(place, '/file', { path })).body
}

export function searchKnowledge(place: KnowledgePlace, text: string): Promise<{ hits: { path: string, snippet: string }[], truncated: boolean }> {
  return get(place, '/search', { q: text })
}

const baseName = (path: string) => path.slice(path.lastIndexOf('/') + 1)

export function stateLabel(s: KnowledgeState): string {
  const branch = s.branch || 'no branch'
  if (!s.id)
    return s.branch ? `${branch} · project folder` : 'Project folder'
  if (s.path)
    return `${branch} · worktree ${baseName(s.id)}`
  return s.remote ? `${branch} · remote, last fetch` : branch
}

const MARKDOWN_RE = /\.(?:md|mdx|markdown)$/i
const QUERY_RE = /[?#].*$/

export function isMarkdown(path: string): boolean {
  return MARKDOWN_RE.test(path)
}

/** The document a relative link in `from` points to, or null for a link that leaves the folder. */
export function resolveLink(from: string, href: string): string | null {
  const target = href.replace(QUERY_RE, '')
  if (!target)
    return null
  const parts = target.startsWith('/') ? [] : from.split('/').slice(0, -1)
  for (const part of target.split('/')) {
    if (part === '..') {
      if (!parts.length)
        return null
      parts.pop()
    }
    else if (part && part !== '.') {
      parts.push(part)
    }
  }
  try {
    return decodeURIComponent(parts.join('/'))
  }
  catch {
    return null
  }
}
