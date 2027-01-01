import { describe, expect, it } from 'vitest'
import { resolveLink, stateLabel } from './projectDocs'

describe('resolveLink', () => {
  it.each([
    ['docs/a.md', 'b.md', 'docs/b.md'],
    ['docs/a.md', './sub/b.md#part', 'docs/sub/b.md'],
    ['docs/a.md', '../README.md', 'README.md'],
    ['docs/a.md', '/docs/b%20c.md', 'docs/b c.md'],
    ['docs/a.md', '../../outside.md', null],
    ['docs/a.md', '#part', null],
    ['docs/a.md', '%E0%A4%A', null],
  ])('from %s to %s', (from, href, want) => {
    expect(resolveLink(from, href)).toBe(want)
  })
})

it('says where a state comes from', () => {
  expect([
    { id: '', branch: 'main', path: '/p' },
    { id: '', branch: '' },
    { id: 'worktree:/w/shop-a', branch: 'feat/a', path: '/w/shop-a' },
    { id: 'refs/heads/feat/b', branch: 'feat/b' },
    { id: 'refs/remotes/origin/feat/c', branch: 'origin/feat/c', remote: true },
  ].map(stateLabel)).toEqual(['main · project folder', 'Project folder', 'feat/a · worktree shop-a', 'feat/b', 'origin/feat/c · remote, last fetch'])
})
