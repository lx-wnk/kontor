import type { GitHubChecks, GitHubRepoSummary, GitHubReviewState, Involvement } from '@/features/cockpit'

export type GitHubFilter = 'review' | 'mine' | 'assigned' | 'mention' | 'all'

export const GH_FILTERS: { id: GitHubFilter, label: string }[] = [
  { id: 'review', label: 'Review requested' },
  { id: 'mine', label: 'Your pull requests' },
  { id: 'assigned', label: 'Assigned issues' },
  { id: 'mention', label: 'Mentioned' },
  { id: 'all', label: 'All' },
]

export interface GitHubItem {
  id: string
  type: 'pr' | 'issue'
  repo: string
  number: number
  title: string
  author: string
  url: string
  updatedAt: string
  createdAt?: string
  involvement: Involvement[]
  checks?: GitHubChecks
  reviewState: GitHubReviewState
}

export function flattenItems(repos: GitHubRepoSummary[]): GitHubItem[] {
  const out: GitHubItem[] = []
  for (const r of repos) {
    for (const p of r.pullRequests) {
      out.push({ id: `${r.repo}#${p.number}`, type: 'pr', repo: r.repo, number: p.number, title: p.title, author: p.author, url: p.url, updatedAt: p.updatedAt, createdAt: p.createdAt, involvement: p.involvement ?? [], checks: p.checks, reviewState: p.reviewState ?? null })
    }
    for (const i of r.issues ?? []) {
      out.push({ id: `${r.repo}#${i.number}i`, type: 'issue', repo: r.repo, number: i.number, title: i.title, author: i.author, url: i.url, updatedAt: i.updatedAt, createdAt: i.createdAt, involvement: i.involvement ?? [], reviewState: null })
    }
  }
  return out.sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))
}

export function matchesFilter(item: GitHubItem, filter: GitHubFilter): boolean {
  switch (filter) {
    case 'review': return item.involvement.includes('review_requested')
    case 'mine': return item.type === 'pr' && item.involvement.includes('author')
    case 'assigned': return item.type === 'issue' && item.involvement.includes('assignee')
    case 'mention': return item.involvement.includes('mentioned')
    case 'all': return true
  }
}

export function filterCounts(items: GitHubItem[]): Record<GitHubFilter, number> {
  const counts = {} as Record<GitHubFilter, number>
  for (const f of GH_FILTERS) counts[f.id] = items.filter(i => matchesFilter(i, f.id)).length
  return counts
}

export function isFresh(item: GitHubItem, seenAt: number): boolean {
  return Date.parse(item.updatedAt) > seenAt
}

export type PillTone = 'working' | 'waiting' | 'idle' | 'error' | 'info'
export interface Pill { tone: PillTone, text: string }

export function ciPill(checks?: GitHubChecks): Pill | null {
  switch (checks?.state) {
    case 'success': return { tone: 'working', text: 'Checks passing' }
    case 'failure': return { tone: 'error', text: 'Failing' }
    case 'pending': return { tone: 'idle', text: 'Pending' }
    default: return null
  }
}

// Gold (waiting) is reserved for a review requested from the user.
export function reviewPill(item: GitHubItem): Pill | null {
  if (item.type !== 'pr')
    return null
  if (item.involvement.includes('review_requested'))
    return { tone: 'waiting', text: 'Review requested' }
  switch (item.reviewState) {
    case 'approved': return { tone: 'working', text: 'Approved' }
    case 'changes_requested': return { tone: 'info', text: 'Changes requested' }
    case 'review_required': return { tone: 'idle', text: 'Awaiting review' }
    default: return null
  }
}

export type GHSort = 'updated-desc' | 'updated-asc' | 'created-desc' | 'created-asc'

export const GH_SORT_OPTIONS: { value: GHSort, label: string }[] = [
  { value: 'updated-desc', label: 'Updated (newest)' },
  { value: 'updated-asc', label: 'Updated (oldest)' },
  { value: 'created-desc', label: 'Created (newest)' },
  { value: 'created-asc', label: 'Created (oldest)' },
]

export function sortItems(items: GitHubItem[], sort: GHSort): GitHubItem[] {
  const copy = [...items]
  switch (sort) {
    case 'updated-desc': return copy.sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))
    case 'updated-asc': return copy.sort((a, b) => a.updatedAt.localeCompare(b.updatedAt))
    case 'created-desc': return copy.sort((a, b) => {
      if (!a.createdAt && !b.createdAt)
        return 0
      if (!a.createdAt)
        return 1
      if (!b.createdAt)
        return -1
      return b.createdAt.localeCompare(a.createdAt)
    })
    case 'created-asc': return copy.sort((a, b) => {
      if (!a.createdAt && !b.createdAt)
        return 0
      if (!a.createdAt)
        return 1
      if (!b.createdAt)
        return -1
      return a.createdAt.localeCompare(b.createdAt)
    })
  }
}

export function groupByRepo(items: GitHubItem[]): { repo: string, items: GitHubItem[] }[] {
  const groups: { repo: string, items: GitHubItem[] }[] = []
  const index = new Map<string, number>()
  for (const item of items) {
    let idx = index.get(item.repo)
    if (idx === undefined) {
      idx = groups.length
      index.set(item.repo, idx)
      groups.push({ repo: item.repo, items: [] })
    }
    groups[idx].items.push(item)
  }
  return groups
}

export function excludeEntries(raw: string): string[] {
  return raw.split(',').map(s => s.trim()).filter(Boolean)
}

// Appends repo unless an entry (case-insensitive) already covers it.
export function addExclude(raw: string, repo: string): string {
  const entries = excludeEntries(raw)
  const owner = repo.split('/')[0].toLowerCase()
  if (entries.some(e => e.toLowerCase() === repo.toLowerCase() || e.toLowerCase() === `${owner}/*`))
    return entries.join(', ')
  return [...entries, repo].join(', ')
}
