import type { GitHubRepoSummary } from '@/features/cockpit'
import { describe, expect, it } from 'vitest'
import { addExclude, ciPill, excludeEntries, filterCounts, flattenItems, groupByRepo, isFresh, matchesFilter, reviewPill, sortItems } from './githubModel'

const checks = { state: 'success' as const, passed: 1, failed: 0, total: 1, url: '' }
const repos: GitHubRepoSummary[] = [
  {
    repo: 'a/app',
    pullRequests: [
      { number: 1, title: 'Mine', author: 'me', url: 'u1', draft: false, updatedAt: '2026-12-18T10:00:00Z', createdAt: '2026-12-10T10:00:00Z', involvement: ['author'], reviewState: 'approved', checks },
      { number: 2, title: 'Review me', author: 'x', url: 'u2', draft: false, updatedAt: '2026-12-19T10:00:00Z', createdAt: '2026-12-15T10:00:00Z', involvement: ['review_requested', 'mentioned'], reviewState: 'review_required' },
    ],
    issues: [{ number: 3, title: 'Bug', author: 'x', url: 'u3', updatedAt: '2026-12-17T10:00:00Z', createdAt: '2026-12-05T10:00:00Z', involvement: ['assignee'] }],
  },
  { repo: 'b/lib', pullRequests: [{ number: 1, title: 'Old server', author: 'y', url: 'u4', draft: false, updatedAt: '2026-12-01T10:00:00Z' }] },
]

describe('githubModel', () => {
  const items = flattenItems(repos)

  it('flattens all items, tolerating a server without involvement', () => {
    expect(items).toHaveLength(4)
    expect(items.find(i => i.title === 'Old server')!.involvement).toEqual([])
  })

  it('partitions by involvement', () => {
    expect(items.filter(i => matchesFilter(i, 'review')).map(i => i.number)).toEqual([2])
    expect(items.filter(i => matchesFilter(i, 'mine')).map(i => i.title)).toEqual(['Mine'])
    expect(items.filter(i => matchesFilter(i, 'assigned')).map(i => i.title)).toEqual(['Bug'])
    expect(filterCounts(items)).toEqual({ review: 1, mine: 1, assigned: 1, mention: 1, all: 4 })
  })

  it('marks items updated after the last visit as fresh', () => {
    const fresh = items.filter(i => isFresh(i, Date.parse('2026-12-18T00:00:00Z'))).map(i => i.title)
    expect(fresh).toHaveLength(2)
    expect(fresh).toContain('Review me')
    expect(fresh).toContain('Mine')
  })

  it('uses gold only for a review requested from the user', () => {
    const reviewMe = items.find(i => i.title === 'Review me')!
    const mine = items.find(i => i.title === 'Mine')!
    const bug = items.find(i => i.title === 'Bug')!
    expect(reviewPill(reviewMe)).toEqual({ tone: 'waiting', text: 'Review requested' })
    expect(reviewPill(mine)).toEqual({ tone: 'working', text: 'Approved' })
    expect(reviewPill(bug)).toBeNull()
    expect(ciPill(checks)?.text).toBe('Checks passing')
    expect(ciPill({ ...checks, state: 'none' })).toBeNull()
  })

  it('sorts by updated descending (default)', () => {
    expect(sortItems(items, 'updated-desc').map(i => i.title)).toEqual(['Review me', 'Mine', 'Bug', 'Old server'])
  })

  it('sorts by updated ascending', () => {
    expect(sortItems(items, 'updated-asc').map(i => i.title)).toEqual(['Old server', 'Bug', 'Mine', 'Review me'])
  })

  it('sorts by created descending, items without createdAt go last', () => {
    const sorted = sortItems(items, 'created-desc')
    expect(sorted.map(i => i.title)).toEqual(['Review me', 'Mine', 'Bug', 'Old server'])
    expect(sorted[3].createdAt).toBeUndefined()
  })

  it('sorts by created ascending, items without createdAt go last', () => {
    const sorted = sortItems(items, 'created-asc')
    expect(sorted.map(i => i.title)).toEqual(['Bug', 'Mine', 'Review me', 'Old server'])
    expect(sorted[3].createdAt).toBeUndefined()
  })

  it('groups by repository preserving item order', () => {
    const groups = groupByRepo(items)
    expect(groups.map(g => g.repo)).toEqual(['a/app', 'b/lib'])
    expect(groups[0].items).toHaveLength(3)
    expect(groups[1].items).toHaveLength(1)
    expect(groups[1].items[0].title).toBe('Old server')
  })

  it('groups follow input order (sorted order)', () => {
    const sorted = sortItems(items, 'updated-asc')
    const groups = groupByRepo(sorted)
    expect(groups[0].repo).toBe('b/lib')
    expect(groups[1].repo).toBe('a/app')
  })

  it('appends an exclusion once and keeps existing entries', () => {
    expect(addExclude('', 'a/app')).toBe('a/app')
    expect(addExclude('x/y, z/*', 'a/app')).toBe('x/y, z/*, a/app')
    expect(addExclude('A/App', 'a/app')).toBe('A/App')
    expect(addExclude('a/*', 'A/other')).toBe('a/*')
    expect(excludeEntries(' x/y , ,z/*')).toEqual(['x/y', 'z/*'])
  })
})
