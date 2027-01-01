import type { GraphResponse } from '../../src/features/hub/graphApi'
import type { NoteRefsResponse } from '../../src/features/knowhow/noteRefs'
import { execFileSync } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join } from 'node:path'
import { expect, test } from '@playwright/test'
import { parkPointerOffNav, stubAgents } from './helpers'

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('agent-active-view', 'knowhow'))
})

// The e2e server runs without a vault, so both new routes answer for real here.
test('without a vault the page shows one notice that opens the Obsidian settings', async ({ page, request }) => {
  await stubAgents(page)
  const refs = await request.get('/api/obsidian/references')
  expect(refs.status()).toBe(200)
  expect(await refs.json()).toEqual({ configured: false, refs: [] })
  expect((await request.get('/api/obsidian/note?path=a.md')).status()).toBe(503)

  await page.goto('/', { waitUntil: 'domcontentloaded' })
  await expect(page.getByTestId('knowhow-unconfigured')).toBeVisible()
  await expect(page.locator('[data-testid="knowhow-view"] .k-notice')).toHaveCount(1)
  await page.getByTestId('knowhow-configure').click()
  await expect(page.locator('#s-obsidian')).toBeVisible()
})

const now = Date.now()
const graph: GraphResponse = {
  configured: true,
  notes: [
    ['Projects/kontor/Overview.md', now - 2 * 3600_000],
    ['Decisions/ADR-0021.md', now - 600_000],
    ['Lessons/go-vet-module-wide.md', now - 86_400_000],
  ],
  links: [[0, 1], [2, 0]],
}
const refs: NoteRefsResponse = {
  configured: true,
  refs: [
    { path: 'Projects/kontor/Overview.md', sessionId: 'sess-a', kind: 'wrote', atMs: now - 60_000 },
    { path: 'Projects/kontor/Overview.md', sessionId: 'sess-b', kind: 'read', atMs: now - 120_000 },
  ],
}
const agent = {
  pid: 7001,
  sessionId: 'sess-a',
  provider: 'claude',
  projectName: 'kontor',
  projectPath: '/repo/kontor',
  cwd: '/repo/kontor',
  sessionTitle: 'Redesign know-how',
  status: 'active',
  working: true,
  lastActivity: new Date(now).toISOString(),
  uptime: 120,
  tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
  costEstimate: 0,
  lastTools: [],
  tasks: [],
  subagents: [],
}

test('a note shows its body, linked notes and the agents that used it, and an agent opens in Fleet', async ({ page }) => {
  await stubAgents(page, [agent])
  await page.route('**/api/obsidian/graph', route => route.fulfill({ json: graph }))
  await page.route('**/api/obsidian/references', route => route.fulfill({ json: refs }))
  await page.route('**/api/obsidian/note?**', (route) => {
    const path = new URL(route.request().url()).searchParams.get('path')!
    route.fulfill({ json: { path, body: `---\ntype: x\n---\n## Ground rules\n\n- The server binds to 127.0.0.1.\n\n<img src=x onerror="window.__xss=1">`, mtimeMs: now } })
  })

  await page.goto('/', { waitUntil: 'domcontentloaded' })
  await parkPointerOffNav(page)
  const rows = page.getByTestId('knowhow-row')
  await expect(rows).toHaveCount(3)
  await expect(rows.nth(0)).toContainText('ADR-0021')
  await expect(rows.filter({ hasText: 'Overview' })).toContainText('2 agents')

  await rows.filter({ hasText: 'Overview' }).getByRole('button').click()
  const note = page.getByTestId('knowhow-note')
  await expect(note.getByRole('heading', { level: 2, name: 'Overview' })).toBeVisible()
  await expect(note.getByTestId('knowhow-note-body').getByRole('heading', { name: 'Ground rules' })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBeUndefined()
  await expect(note.getByTestId('knowhow-linked')).toHaveText(['ADR-0021', 'go-vet-module-wide'])
  await expect(note.getByTestId('knowhow-used')).toHaveCount(2)
  await expect(note.getByTestId('knowhow-used').first()).toContainText('kontor · Redesign know-how')
  await expect(note.getByTestId('knowhow-used').first()).toContainText('Wrote')

  await page.getByTestId('knowhow-folder').filter({ hasText: 'Lessons' }).click()
  await expect(rows).toHaveCount(1)
  await page.getByTestId('knowhow-search').fill('nothing')
  await expect(page.getByTestId('knowhow-list')).toContainText('No note matches')

  await note.getByTestId('knowhow-used').first().getByRole('button').click()
  await expect(page.getByTestId('nav-item-fleet')).toHaveAttribute('aria-current', 'page')
})

const git = (dir: string, ...args: string[]) => execFileSync('git', ['-C', dir, '-c', 'user.name=t', '-c', 'user.email=t@example.org', '-c', 'commit.gpgsign=false', ...args])

// Real server, real repository: what a branch holds is the point here.
test('a project shows its documents as they are on the branch that is picked', async ({ page, request, baseURL }) => {
  const dir = mkdtempSync(join(tmpdir(), 'kontor-knowhow-'))
  const put = (path: string, text: string) => {
    mkdirSync(dirname(join(dir, path)), { recursive: true })
    writeFileSync(join(dir, path), text)
  }
  const headers = { Origin: baseURL! }
  const slug = `knowhow-${Date.now()}`
  git(dir, 'init', '-q', '-b', 'main')
  put('.gitignore', 'outputs/\n')
  put('docs/plan.md', '# Plan\n\nThe board has **nine** fields. See [the rules](rules.md).')
  put('docs/rules.md', '# Rules\n\nThree in a row wins.')
  git(dir, 'add', '.')
  git(dir, 'commit', '-qm', 'one')
  git(dir, 'switch', '-qc', 'feat/big-board')
  put('docs/plan.md', '# Plan\n\nThe board has **sixteen** fields.')
  put('.agent-context/memory/lessons.md', '# Lessons\n\nThe sixteen fields need their own win check.')
  git(dir, 'add', '.')
  git(dir, 'commit', '-qm', 'two')
  git(dir, 'switch', '-q', 'main')
  put('outputs/report.md', '# Report\n\nAll games end.')

  const project = await (await request.post('/api/projects', { headers, data: { name: 'Xandos', slug } })).json() as { id: string }
  try {
    expect((await request.post(`/api/projects/${project.id}/folders`, { headers, data: { path: dir, isDefault: true } })).ok()).toBe(true)
    await stubAgents(page)
    await page.goto('/', { waitUntil: 'domcontentloaded' })
    await parkPointerOffNav(page)
    await page.locator('#knowhow-source').click()
    await page.getByRole('option', { name: 'Xandos' }).first().click()

    const rows = page.getByTestId('knowhow-row')
    await expect(rows).toHaveCount(3)
    await expect(rows.filter({ hasText: 'report.md' })).toContainText('Not in git')
    await rows.filter({ hasText: 'plan.md' }).getByRole('button').click()
    await expect(page.getByTestId('knowledge-body')).toContainText('nine fields')

    await page.locator('#knowledge-state').click()
    await page.getByRole('option', { name: 'feat/big-board' }).click()
    await expect(rows).toHaveCount(4)
    await expect(page.getByTestId('knowledge-body')).toContainText('sixteen fields')
    await page.getByTestId('knowhow-search').fill('win check')
    await expect(rows).toHaveCount(1)
    await expect(page.getByTestId('knowhow-snippet')).toContainText('need their own win check')
  }
  finally {
    await request.delete(`/api/projects/${project.id}`, { headers })
    rmSync(dir, { recursive: true, force: true })
  }
})
