import type { GitHubRepoSummary } from '@/features/cockpit'
import { describe, expect, it } from 'vitest'
import { addExclude, ciPill, excludeEntries, filterCounts, flattenItems, isFresh, matchesFilter, reviewPill } from './githubModel'

const checks = { state: 'success' as const, passed: 1, failed: 0, total: 1, url: '' }
const repos: GitHubRepoSummary[] = [
  {
    repo: 'a/app',
    pullRequests: [
      { number: 1, title: 'Mine', author: 'me', url: 'u1', draft: false, updatedAt: '2026-12-18T10:00:00Z', involvement: ['author'], reviewState: 'approved', checks },
      { number: 2, title: 'Review me', author: 'x', url: 'u2', draft: false, updatedAt: '2026-12-19T10:00:00Z', involvement: ['review_requested', 'mentioned'], reviewState: 'review_required' },
    ],
    issues: [{ number: 3, title: 'Bug', author: 'x', url: 'u3', updatedAt: '2026-12-17T10:00:00Z', involvement: ['assignee'] }],
  },
  { repo: 'b/lib', pullRequests: [{ number: 1, title: 'Old server', author: 'y', url: 'u4', draft: false, updatedAt: '2026-12-01T10:00:00Z' }] },
]

describe('githubModel', () => {
  const items = flattenItems(repos)

  it('flattens newest first, tolerating a server without involvement', () => {
    expect(items.map(i => i.title)).toEqual(['Review me', 'Mine', 'Bug', 'Old server'])
    expect(items[3].involvement).toEqual([])
  })

  it('partitions by involvement', () => {
    expect(items.filter(i => matchesFilter(i, 'review')).map(i => i.number)).toEqual([2])
    expect(items.filter(i => matchesFilter(i, 'mine')).map(i => i.title)).toEqual(['Mine'])
    expect(items.filter(i => matchesFilter(i, 'assigned')).map(i => i.title)).toEqual(['Bug'])
    expect(filterCounts(items)).toEqual({ review: 1, mine: 1, assigned: 1, mention: 1, all: 4 })
  })

  it('marks items updated after the last visit as fresh', () => {
    expect(items.filter(i => isFresh(i, Date.parse('2026-12-18T00:00:00Z'))).map(i => i.title)).toEqual(['Review me', 'Mine'])
  })

  it('uses gold only for a review requested from the user', () => {
    expect(reviewPill(items[0])).toEqual({ tone: 'waiting', text: 'Review requested' })
    expect(reviewPill(items[1])).toEqual({ tone: 'working', text: 'Approved' })
    expect(reviewPill(items[2])).toBeNull()
    expect(ciPill(checks)?.text).toBe('Checks passing')
    expect(ciPill({ ...checks, state: 'none' })).toBeNull()
  })

  it('appends an exclusion once and keeps existing entries', () => {
    expect(addExclude('', 'a/app')).toBe('a/app')
    expect(addExclude('x/y, z/*', 'a/app')).toBe('x/y, z/*, a/app')
    expect(addExclude('A/App', 'a/app')).toBe('A/App')
    expect(addExclude('a/*', 'A/other')).toBe('a/*')
    expect(excludeEntries(' x/y , ,z/*')).toEqual(['x/y', 'z/*'])
  })
})
