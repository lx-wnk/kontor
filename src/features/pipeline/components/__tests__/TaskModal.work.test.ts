import type { TaskChanges, TaskFilePatch, TaskPullRequest } from '@/features/pipeline/taskWork'
import type { PipelineTask } from '@/types'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { usePairing } from '@/composables/usePairing'
import TaskModal from '@/features/pipeline/components/TaskModal.vue'

const toast = vi.hoisted(() => ({ error: vi.fn(), success: vi.fn(), info: vi.fn() }))
vi.mock('@/composables/useToast', () => ({ toast }))

const PATCH = 'diff --git a/src/a.ts b/src/a.ts\n--- a/src/a.ts\n+++ b/src/a.ts\n@@ -1,3 +1,3 @@\n one\n-two\n+<img src=x onerror="alert(1)">\n three\n'

function makeTask(over: Partial<PipelineTask> = {}): PipelineTask {
  return {
    id: 't1',
    slug: 'my-task',
    title: 'My task',
    cwd: '/repo',
    worktreePath: '/wt/my-task',
    currentStage: 'done',
    latestStageRunStatus: 'done',
    createdAt: '2026-12-26T10:00:00Z',
    updatedAt: '2026-12-26T10:00:00Z',
    maxIterations: 20,
    ...over,
  } as PipelineTask
}

const ON = { enabled: true, reason: '' }
const off = (reason: string) => ({ enabled: false, reason })

function makeChanges(over: Partial<TaskChanges> = {}): TaskChanges {
  return {
    available: true,
    reason: '',
    branch: 'feat/my-task',
    target: 'main',
    hasWorktree: true,
    branchIsKontors: true,
    base: 'aa',
    head: 'bb',
    revision: 'cc',
    commits: [{ sha: 'bb', subject: 'work' }],
    files: [{ path: 'src/a.ts', oldPath: null, status: 'modified', additions: 1, deletions: 1, binary: false }],
    truncated: false,
    dirty: [],
    dirtyCount: 0,
    actions: { followUp: ON, merge: ON, pullRequest: ON, discard: ON },
    outcome: null,
    ...over,
  }
}

// The server, as far as the dialog asks it.
let changes: TaskChanges
let pr: TaskPullRequest | null
let patch: TaskFilePatch
let task: PipelineTask
let posts: Record<string, () => Response | Promise<Response>>
const sent: { url: string, body: any }[] = []

async function server(input: string, init?: RequestInit): Promise<Response> {
  const url = new URL(input, 'http://x')
  if (init?.method === 'POST') {
    sent.push({ url: url.pathname, body: JSON.parse(init.body as string) })
    return posts[url.pathname.split('/').pop()!]()
  }
  switch (url.pathname) {
    case `/api/tasks/${task.id}`: return Response.json(task)
    case `/api/tasks/${task.id}/changes`: return Response.json(changes)
    case `/api/tasks/${task.id}/changes/file`: return Response.json(patch)
    case `/api/tasks/${task.id}/pull-request`: return pr ? Response.json(pr) : Response.json({ error: 'gh: not logged in' }, { status: 502 })
    default: return Response.json(url.pathname.startsWith('/api/tasks/') || url.pathname === '/api/agents' ? [] : {})
  }
}
const fetchMock = vi.fn(server)

async function open() {
  const w = mount(TaskModal, {
    props: { task },
    attachTo: document.body,
    global: { stubs: { teleport: true, transition: true, TaskOverviewTab: true, AuditLogTab: true, PluginSlot: { template: '<i data-testid="plugin-slot" />' } } },
  })
  await flushPromises()
  return w
}
type Modal = Awaited<ReturnType<typeof open>>

const button = (w: Modal, text: string) => w.findAll('button').find(b => b.text() === text)
async function click(w: Modal, text: string): Promise<void> {
  await button(w, text)!.trigger('click')
  await flushPromises()
}
const tab = (w: Modal, name: string) => w.findAll('[role="tab"]').find(t => t.text().startsWith(name))
async function openChanges(w: Modal): Promise<void> {
  await tab(w, 'Changes')!.trigger('click')
  await flushPromises()
}
async function openFile(w: Modal): Promise<void> {
  await openChanges(w)
  await w.get('[data-testid="diff-file"] > button').trigger('click')
  await flushPromises()
}
async function comment(w: Modal, line: string, text: string): Promise<void> {
  await w.get(`[data-line="${line}"]`).trigger('click')
  await w.get(`textarea[aria-label^="Comment on"]`).setValue(text)
  await click(w, 'Save')
}
const stored = (id = 't1') => JSON.parse(localStorage.getItem(`task-comments:${id}`) ?? '{"comments":[]}').comments

beforeEach(() => {
  localStorage.clear()
  sent.length = 0
  posts = {}
  pr = null
  patch = { patch: PATCH, tooLarge: false }
  changes = makeChanges()
  task = makeTask()
  usePairing().paired.value = true
  vi.stubGlobal('fetch', fetchMock)
})
afterEach(() => vi.clearAllMocks())

describe('changes tab', () => {
  it('shows branch, counts, line numbers and signs, and keeps markup in a line as text', async () => {
    const w = await open()
    await openFile(w)
    const text = w.get('[data-testid="task-changes"]').text()
    expect(text).toContain('feat/my-task → main')
    expect(text).toContain('1 commit')
    expect(text).toContain('0 uncommitted files')
    expect(w.findAll('[data-testid="diff-line"]').map(r => r.findAll('td').map(d => d.text()).join('|'))).toEqual([
      '||@@ -1,3 +1,3 @@',
      '11||one',
      '2|-|two',
      '2|+|<img src=x onerror="alert(1)">',
      '33||three',
    ])
    expect(w.find('img').exists()).toBe(false)
  })

  it('is not offered for a job', async () => {
    task = makeTask({ kind: 'job' })
    const w = await open()
    expect(tab(w, 'Changes')).toBeUndefined()
    expect(w.find('[data-testid="task-outcome-bar"]').exists()).toBe(false)
  })

  it('says why there is nothing to show', async () => {
    changes = makeChanges({ available: false, reason: 'This task worked directly in /repo.', files: [] })
    const w = await open()
    await openChanges(w)
    expect(w.get('[data-testid="changes-unavailable"]').text()).toBe('This task worked directly in /repo.')
  })

  it('says so for no changes, a cut list, a binary file and one that is too large', async () => {
    changes = makeChanges({ files: [] })
    let w = await open()
    await openChanges(w)
    expect(w.get('[data-testid="task-changes"]').text()).toContain('No changes.')
    expect(w.get('[data-testid="task-changes"]').text()).toContain('Ignored files and untracked files under node_modules are not shown.')

    changes = makeChanges({ truncated: true, files: [{ ...makeChanges().files[0], binary: true }] })
    w = await open()
    await openFile(w)
    expect(w.get('[data-testid="task-changes"]').text()).toContain('Only the first 1 files are listed.')
    expect(w.get('[data-testid="diff-file"]').text()).toContain('Binary file')

    changes = makeChanges()
    patch = { patch: '', tooLarge: true }
    w = await open()
    await openFile(w)
    expect(w.get('[data-testid="diff-file"]').text()).toContain('Too large to show here')
  })

  it('shows an error with a retry', async () => {
    task = makeTask({ currentStage: 'implementation', latestStageRunStatus: 'running' })
    const w = await open()
    fetchMock.mockImplementationOnce(async () => Response.json({ error: 'git: bad object' }, { status: 500 }))
    await openChanges(w)
    expect(w.get('[role="alert"]').text()).toContain('git: bad object')
    await click(w, 'Try again')
    expect(w.find('[role="alert"]').exists()).toBe(false)
    expect(w.find('[data-testid="diff-file"]').exists()).toBe(true)
  })

  it('shows 2000 lines of a long file and the rest on request', async () => {
    patch.patch = `--- a/x\n+++ b/x\n@@ -0,0 +1,2100 @@\n${'+x\n'.repeat(2100)}`
    const w = await open()
    await openFile(w)
    const count = () => w.element.querySelectorAll('[data-testid="diff-line"]').length
    expect(count()).toBe(2000)
    const more = [...(w.element as HTMLElement).querySelectorAll<HTMLElement>('[data-testid="diff-file"] button')].at(-1)!
    expect(more.textContent).toContain('Show the remaining 101 lines')
    more.click()
    await flushPromises()
    expect(count()).toBe(2101)
  }, 60_000)

  it('moves between lines with the arrow keys from one tab stop', async () => {
    const w = await open()
    await openFile(w)
    const lines = w.findAll<HTMLButtonElement>('[data-line]')
    expect(lines.map(l => l.attributes('aria-label'))).toEqual(['Comment on line 1', 'Comment on removed line 2', 'Comment on line 2', 'Comment on line 3'])
    expect(lines.filter(l => l.attributes('tabindex') === '0')).toHaveLength(1)
    lines[0].element.focus()
    await lines[0].trigger('keydown', { key: 'ArrowDown' })
    expect(document.activeElement).toBe(lines[1].element)
    expect(lines[1].attributes('tabindex')).toBe('0')
  })
})

describe('line comments', () => {
  it('survive a closed dialog, are counted in the tab, and stay with their task', async () => {
    const w = await open()
    await openFile(w)
    await comment(w, 'new:2', 'No markup here')
    expect(tab(w, 'Changes')!.text()).toBe('Changes (1)')
    expect(stored()).toMatchObject([{ path: 'src/a.ts', line: 2, side: 'new', quote: '<img src=x onerror="alert(1)">', text: 'No markup here', revision: 'cc' }])

    task = makeTask({ id: 't2' })
    await w.setProps({ task })
    await flushPromises()
    expect(tab(w, 'Changes')!.text()).toBe('Changes')
    w.unmount()

    task = makeTask()
    const again = await open()
    expect(tab(again, 'Changes')!.text()).toBe('Changes (1)')
    await openChanges(again)
    expect(again.get('[data-testid="diff-comment"]').text()).toContain('No markup here')
    expect(again.find('[data-testid="diff-detached"]').exists()).toBe(false)
  })

  it('can be edited and deleted', async () => {
    const w = await open()
    await openFile(w)
    await comment(w, 'old:2', 'first')
    await click(w, 'Edit')
    await w.get('[data-testid="diff-comment"] textarea').setValue('second')
    await click(w, 'Cancel')
    expect(stored()[0].text).toBe('first')
    await click(w, 'Edit')
    await w.get('[data-testid="diff-comment"] textarea').setValue('second')
    await click(w, 'Save')
    expect(stored()).toMatchObject([{ side: 'old', line: 2, text: 'second' }])
    await click(w, 'Delete')
    expect(localStorage.getItem('task-comments:t1')).toBeNull()
  })

  it('keeps an unsaved text when the dialog closes', async () => {
    const w = await open()
    await openFile(w)
    await w.get('[data-line="new:1"]').trigger('click')
    await w.get('textarea[aria-label="Comment on line 1"]').setValue('half a thou')
    await w.setProps({ task: null })
    expect(stored()).toMatchObject([{ draft: 'half a thou' }])
  })

  it('moves to the top of the file when its line is gone, and is still sent', async () => {
    const w = await open()
    await openFile(w)
    await comment(w, 'new:2', 'Why?')
    changes = makeChanges({ revision: 'dd' })
    patch.patch = PATCH.replace('<img src=x onerror="alert(1)">', 'other')
    await click(w, 'Refresh')
    expect(w.get('[data-testid="diff-detached"]').text()).toContain('Written on an earlier version')
    expect(w.get('[data-testid="diff-detached"]').text()).toContain('Why?')

    changes = makeChanges({ revision: 'ee', files: [] })
    await click(w, 'Refresh')
    expect(w.get('[data-testid="orphan-comments"]').text()).toContain('src/a.ts, line 2')

    posts['follow-up'] = () => Response.json({}, { status: 202 })
    await click(w, 'Request changes')
    await w.get('[data-testid="request-changes"]').trigger('submit')
    expect(sent[0].body.comments).toEqual([{ path: 'src/a.ts', line: 2, side: 'new', quote: '<img src=x onerror="alert(1)">', text: 'Why?' }])
  })

  it('keeps an unsaved comment\'s field while it is emptied, also when its file is gone', async () => {
    localStorage.setItem('task-comments:t1', JSON.stringify({ message: '', comments: [
      { id: 'c1', path: 'src/gone.ts', line: 1, side: 'new', quote: 'x', text: '', draft: 'Why?', revision: 'aa' },
    ] }))
    const w = await open()
    await openChanges(w)
    await w.get('[data-testid="orphan-comments"] textarea').setValue('')
    expect(w.find('[data-testid="orphan-comments"] textarea').exists()).toBe(true)
  })
})

describe('request changes', () => {
  it('sends text and comments, and drops them only once they were taken', async () => {
    const w = await open()
    await openFile(w)
    await comment(w, 'new:1', 'A')
    await click(w, 'Request changes')
    const form = w.get('[data-testid="request-changes"]')
    expect(form.text()).toContain('1 line comment will be sent')
    await form.get('textarea').setValue('Please rename')

    posts['follow-up'] = () => Response.json({ error: 'agent is running', code: 'busy' }, { status: 409 })
    await form.trigger('submit')
    await flushPromises()
    expect(w.get('[data-testid="outcome-failure"]').text()).toContain('agent is running')
    expect(stored()).toHaveLength(1)
    expect(form.get('textarea').element.value).toBe('Please rename')

    posts['follow-up'] = () => {
      task = makeTask({ currentStage: 'implementation', latestStageRunStatus: 'pending' })
      return Response.json({}, { status: 202 })
    }
    await form.trigger('submit')
    await flushPromises()
    expect(sent[1]).toEqual({ url: '/api/tasks/t1/follow-up', body: {
      message: 'Please rename',
      comments: [{ path: 'src/a.ts', line: 1, side: 'new', quote: 'one', text: 'A' }],
      includeChecks: false,
    } })
    expect(localStorage.getItem('task-comments:t1')).toBeNull()
    expect(toast.success).toHaveBeenCalled()
    expect(tab(w, 'Overview')!.attributes('aria-selected')).toBe('true')
  })

  it('sends nothing empty, and no more than 50 comments', async () => {
    const w = await open()
    await click(w, 'Request changes')
    expect(button(w, 'Send')!.attributes('disabled')).toBeDefined()
    w.unmount()

    localStorage.setItem('task-comments:t1', JSON.stringify({ comments: Array.from({ length: 51 }, (_, i) => ({ id: String(i), path: 'a', line: i, side: 'new', quote: '', text: 'x', revision: 'cc' })) }))
    const full = await open()
    await click(full, 'Request changes')
    expect(full.get('[data-testid="request-changes"]').text()).toContain('Only 50 line comments')
    expect(button(full, 'Send')!.attributes('disabled')).toBeDefined()
  })

  it('is offered next to the usual actions for a stopped task with comments', async () => {
    task = makeTask({ currentStage: 'self_review', latestStageRunStatus: 'failed', availableActions: [{ action: 'retry', enabled: true, primary: true }] })
    const w = await open()
    expect(w.find('[data-testid="task-outcome-bar"]').exists()).toBe(false)
    await openFile(w)
    await comment(w, 'new:1', 'A')
    expect(w.findAll('[data-testid="task-outcome-bar"] button').map(b => b.text())).toEqual(['Request changes'])
    expect(button(w, 'Retry Stage')).toBeDefined()

    await w.setProps({ task: { ...task, latestStageRunStatus: 'running' } })
    expect(w.find('[data-testid="task-outcome-bar"]').exists()).toBe(false)
  })
})

describe('outcome bar', () => {
  it('replaces the footer actions of a finished task and keeps the plugin slot', async () => {
    task = makeTask({ availableActions: [{ action: 'retry', enabled: false, reason: 'task is terminal', primary: false }] })
    const w = await open()
    expect(w.findAll('[data-testid="task-outcome-bar"] button').map(b => b.text())).toEqual(['Discard…', 'Request changes', 'Open pull request', 'Merge into main'])
    expect(button(w, 'Retry Stage')).toBeUndefined()
    expect(w.find('[data-testid="plugin-slot"]').exists()).toBe(true)
  })

  it.each([
    ['followUp', 'Request changes'],
    ['merge', 'Merge into main'],
    ['pullRequest', 'Open pull request'],
    ['discard', 'Discard…'],
  ] as const)('shows why %s is off', async (name, label) => {
    changes = makeChanges({ actions: { ...makeChanges().actions, [name]: off('not now') } })
    const w = await open()
    const b = button(w, label)!
    expect(b.attributes('disabled')).toBeDefined()
    expect(w.get(`[id="${b.attributes('aria-describedby')}"]`).text()).toBe(`${label.replace('…', '')}: not now`)
    expect(w.findAll('[data-testid="task-outcome-bar"] button[disabled]')).toHaveLength(1)
  })

  it('names one reason once for several actions, on a cancelled task too', async () => {
    task = makeTask({ currentStage: 'cancelled' })
    changes = makeChanges({ actions: { followUp: off('cancelled'), merge: off('no work'), pullRequest: off('no work'), discard: off('no work') } })
    const w = await open()
    expect(w.findAll('[data-testid="action-reason"]').map(r => r.text())).toEqual(['Request changes: cancelled', 'Merge into main, Open pull request, Discard: no work'])
  })

  it('offers an unpaired browser the way to pair instead, but still Request changes', async () => {
    usePairing().paired.value = false
    const w = await open()
    expect(w.findAll('[data-testid="task-outcome-bar"] button').map(b => b.text())).toEqual(['Copy', 'Request changes'])
    const hint = w.get('[data-testid="pairing-hint"]').text()
    expect(hint).toContain('To do that here')
    expect(hint).not.toContain('answer')
  })

  it('merges on one click, with everything off meanwhile, and shows what stayed', async () => {
    let finish!: (r: Response) => void
    posts.merge = () => new Promise<Response>(resolve => finish = resolve)
    const w = await open()
    await click(w, 'Merge into main')
    expect(w.get('[role="status"]').text()).toBe('Merging…')
    expect(w.findAll('[data-testid="task-outcome-bar"] button').every(b => b.attributes('disabled') !== undefined)).toBe(true)

    const outcome = { kind: 'merged' as const, branch: 'feat/my-task', target: 'main', at: '2026-12-26T12:00:00Z', recoveryRef: null, restoreCommand: null }
    changes = makeChanges({ outcome, actions: { ...makeChanges().actions, merge: off('already merged') } })
    finish(Response.json({ outcome, kept: ['The worktree /wt/my-task could not be removed.'] }))
    await flushPromises()
    expect(sent).toEqual([{ url: '/api/tasks/t1/merge', body: { expectedHead: 'bb' } }])
    expect(w.get('[data-testid="task-outcome"]').text()).toContain('Merged into main on')
    expect(w.get('[data-testid="task-kept"]').text()).toContain('could not be removed')
    expect(w.findAll('[data-testid="task-outcome-bar"] button').map(b => b.text())).toEqual(['Request changes'])
  })

  it('says what a discard takes before it runs, with the focus on the way out', async () => {
    changes = makeChanges({ dirty: ['notes.txt'], dirtyCount: 1, branchIsKontors: false })
    task = makeTask({ draftPrUrl: 'https://github.com/o/r/pull/7', draftPrNumber: 7 })
    posts.discard = () => {
      const gone = off('This work was discarded.')
      changes = makeChanges({ actions: { followUp: gone, merge: gone, pullRequest: gone, discard: gone }, outcome: { kind: 'discarded', branch: 'feat/my-task', target: 'main', at: '2026-12-26T12:00:00Z', recoveryRef: 'refs/kontor/discarded/my-task-1', restoreCommand: 'git branch feat/my-task-restored refs/kontor/discarded/my-task-1' } })
      return Response.json({ kept: [] })
    }
    const w = await open()
    await click(w, 'Discard…')
    const panel = w.get('[data-testid="discard-panel"]').text()
    for (const part of ['existed before the task, so it stays', '1 uncommitted file', 'notes.txt', '.env', 'Pull request #7'])
      expect(panel).toContain(part)
    expect(document.activeElement?.textContent?.trim()).toBe('Keep it')
    await click(w, 'Keep it')
    expect(w.find('[data-testid="discard-panel"]').exists()).toBe(false)
    expect(document.activeElement?.textContent?.trim()).toBe('Discard…')
    expect(sent).toEqual([])

    await click(w, 'Discard…')
    await click(w, 'Discard this work')
    expect(sent).toEqual([{ url: '/api/tasks/t1/discard', body: { expectedHead: 'bb', expectedRevision: 'cc' } }])
    expect(w.get('[data-testid="restore-command"]').text()).toBe('git branch feat/my-task-restored refs/kontor/discarded/my-task-1')
    expect(w.findAll('[data-testid="task-outcome-bar"] button').map(b => b.text())).toEqual(['Copy'])
  })

  it('shows no restore command when there is none', async () => {
    changes = makeChanges({ outcome: { kind: 'discarded', branch: 'feat/my-task', target: 'main', at: '2026-12-26T12:00:00Z', recoveryRef: null, restoreCommand: null } })
    const w = await open()
    expect(w.get('[data-testid="task-outcome"]').text()).toContain('Discarded on')
    expect(w.findAll('[data-testid="task-outcome-bar"] button')).toHaveLength(0)
  })

  it.each(['busy', 'dirty_checkout', 'wrong_branch', 'nested_repo', 'unavailable', 'dirty_worktree', 'conflict'])('passes on a refusal: %s', async (code) => {
    posts.merge = () => Response.json({ error: `because ${code}`, code, files: ['x/y.ts'] }, { status: 409 })
    const w = await open()
    await click(w, 'Merge into main')
    const failure = w.get('[data-testid="outcome-failure"]')
    expect(failure.text()).toContain(`because ${code}`)
    expect(failure.text()).toContain('x/y.ts')
    expect(failure.findAll('button')).toHaveLength(['dirty_worktree', 'conflict'].includes(code) ? 1 : 0)
  })

  it('fills in what the agent can do about a conflict without sending it, next to text already there', async () => {
    posts.merge = () => Response.json({ error: 'conflict', code: 'conflict', files: [] }, { status: 409 })
    const w = await open()
    await click(w, 'Request changes')
    await w.get('[data-testid="request-changes"] textarea').setValue('Mine')
    await click(w, 'Merge into main')
    await click(w, 'Ask the agent to resolve it')
    expect(w.get<HTMLTextAreaElement>('[data-testid="request-changes"] textarea').element.value).toBe('Mine\n\nMerge main into this branch and resolve the conflicts.')
    expect(sent).toHaveLength(1)
  })

  it('offers to have uncommitted files committed while they hold the work back', async () => {
    const dirty = off('The worktree has 2 uncommitted files. Commit or remove them first.')
    changes = makeChanges({ dirty: ['a', 'b'], dirtyCount: 2, actions: { ...makeChanges().actions, merge: dirty, pullRequest: dirty } })
    const w = await open()
    await click(w, 'Ask the agent to commit the 2 uncommitted files')
    expect(w.get<HTMLTextAreaElement>('[data-testid="request-changes"] textarea').element.value).toBe('Commit the remaining changes in the worktree.')
    expect(sent).toEqual([])
  })

  it('reloads when the work changed meanwhile, and says so', async () => {
    posts.merge = () => {
      changes = makeChanges({ head: 'b2' })
      return Response.json({ error: 'stale', code: 'stale' }, { status: 409 })
    }
    const w = await open()
    await click(w, 'Merge into main')
    expect(w.get('[data-testid="outcome-failure"]').text()).toContain('changed since you looked')
    await click(w, 'Merge into main')
    expect(sent[1].body).toEqual({ expectedHead: 'b2' })
  })

  it('reports a failure by toast when the dialog was closed meanwhile', async () => {
    let finish!: (r: Response) => void
    posts['pull-request'] = () => new Promise<Response>(resolve => finish = resolve)
    const w = await open()
    await click(w, 'Open pull request')
    expect(w.get('[role="status"]').text()).toContain('couple of minutes')
    await w.setProps({ task: null })
    finish(Response.json({ error: 'push rejected' }, { status: 502 }))
    await flushPromises()
    expect(toast.error).toHaveBeenCalledWith('push rejected')
  })
})

describe('pull request in the header', () => {
  beforeEach(() => {
    task = makeTask({ draftPrUrl: 'https://github.com/o/r/pull/7', draftPrNumber: 7 })
  })

  it('shows state and failed checks, links only http(s), and sends them on request', async () => {
    pr = { number: 7, url: '', state: 'draft', headSha: 'bb', base: 'main', mergeMethod: '', checks: { state: 'failure', total: 3, failed: [{ name: 'lint', url: 'https://ci/1' }, { name: '<b>evil</b>', url: 'javascript:alert(1)' }] } }
    posts['follow-up'] = () => Response.json({}, { status: 202 })
    const w = await open()
    expect(w.get('[data-testid="task-pr-link"]').text()).toBe('PR #7 · Draft')
    expect(w.get('[data-testid="task-checks-chip"]').text()).toBe('2 of 3 checks failed')
    expect(button(w, 'Push update')).toBeDefined()
    const failed = w.get('[data-testid="failed-checks"]')
    expect(failed.findAll('a').map(a => a.attributes('href'))).toEqual(['https://ci/1'])
    expect(failed.text()).toContain('<b>evil</b>')

    await click(w, 'Send failing checks to the agent')
    expect(sent).toEqual([])
    await w.get('[data-testid="request-changes"]').trigger('submit')
    expect(sent[0].body).toEqual({ message: '', comments: [], includeChecks: true })
  })

  it('keeps asking after a push until GitHub has started the checks', async () => {
    pr = { number: 7, url: '', state: 'draft', headSha: 'old', base: 'main', mergeMethod: '', checks: { state: 'success', total: 1, failed: [] } }
    posts['pull-request'] = () => Response.json(task)
    vi.useFakeTimers()
    try {
      const w = await open()
      await click(w, 'Push update')
      pr = { ...pr, headSha: 'bb', base: 'main', mergeMethod: '', checks: { state: 'none', total: 0, failed: [] } }
      await vi.advanceTimersByTimeAsync(30_000)
      expect(w.find('[data-testid="task-checks-chip"]').exists()).toBe(false)
      pr = { ...pr, checks: { state: 'pending', total: 1, failed: [] } }
      await vi.advanceTimersByTimeAsync(30_000)
      expect(w.get('[data-testid="task-checks-chip"]').text()).toBe('Checks running')
    }
    finally {
      vi.useRealTimers()
    }
  })

  it('keeps the link when the state cannot be read', async () => {
    const w = await open()
    expect(w.get('[data-testid="task-pr-link"]').attributes('href')).toBe('https://github.com/o/r/pull/7')
    expect(w.get('[data-testid="task-pr-load-error"]').text()).toContain('gh: not logged in')
  })

  it('shows how the work ended', async () => {
    task = makeTask({ outcome: 'merged' })
    expect((await open()).get('[data-testid="task-outcome-chip"]').text()).toBe('Merged')
  })
})

describe('merge on GitHub', () => {
  const approval = { url: 'https://github.com/o/r/pull/7', headSha: 'bbbbbbbbbb', base: 'main', at: '2026-12-26T10:00:00Z' }
  beforeEach(() => {
    task = makeTask({ draftPrUrl: approval.url, draftPrNumber: 7 })
    pr = { number: 7, url: approval.url, state: 'open', headSha: 'bb', base: 'main', mergeMethod: 'squash', checks: { state: 'pending', total: 1, failed: [] } }
    posts['merge-approval'] = () => Response.json(task)
  })

  it('is offered only where the project allows it, to a paired browser, for a pull request that is ready', async () => {
    pr!.mergeMethod = ''
    expect((await open()).find('[data-testid="pr-merge"]').exists()).toBe(false)
    pr!.mergeMethod = 'squash'
    pr!.state = 'draft'
    const w = await open()
    expect(w.get('[data-testid="pr-merge"]').text()).toContain('is a draft')
    expect(button(w, 'Approve merge')).toBeUndefined()
    pr!.state = 'open'
    usePairing().paired.value = false
    expect(button(await open(), 'Approve merge')).toBeUndefined()
  })

  it('approves exactly what is on screen, and takes it back', async () => {
    const w = await open()
    await click(w, 'Approve merge')
    expect(sent.at(-1)).toEqual({ url: '/api/tasks/t1/pull-request/merge-approval', body: { approve: true, url: approval.url, headSha: 'bb', base: 'main' } })
    await w.setProps({ task: { ...task, mergeApproval: approval } })
    await flushPromises()
    expect(w.get('[data-testid="pr-merge"]').text()).toContain('merges commit bbbbbbb once all checks are green')
    expect(button(w, 'Approve merge')).toBeUndefined()
    await click(w, 'Withdraw')
    expect(sent.at(-1)!.body).toEqual({ approve: false })
  })

  it('says why it stopped, offers a new approval, and reads the pull request again once it is merged', async () => {
    task.mergeApproval = { ...approval, stopped: true, note: 'A check failed.' }
    const w = await open()
    expect(w.get('[data-testid="pr-merge"]').text()).toContain('A check failed.')
    expect(button(w, 'Approve again')).toBeDefined()
    pr!.state = 'merged'
    await w.setProps({ task: { ...task, mergeApproval: null } })
    await flushPromises()
    expect(w.get('[data-testid="task-pr-link"]').text()).toBe('PR #7 · Merged')
    expect(w.find('[data-testid="pr-merge"]').exists()).toBe(false)
  })
})

describe('the state the user looked at', () => {
  const reads = () => fetchMock.mock.calls.filter(([url]) => /\/(?:changes|changes\/file|pull-request)(?:\?|$)/.test(url)).length
  /** A new state of the work arrives without the user asking for it. */
  async function reloadBehind(w: Modal): Promise<void> {
    await w.setProps({ task: { ...task, latestStageRunStatus: 'failed' } })
    await flushPromises()
  }

  it('is read again neither on a tab switch nor on a task event that changes nothing here', async () => {
    task = makeTask({ draftPrUrl: 'https://github.com/o/r/pull/7', draftPrNumber: 7 })
    pr = { number: 7, url: '', state: 'draft', headSha: 'bb', base: 'main', mergeMethod: '', checks: { state: 'failure', total: 1, failed: [{ name: 'lint', url: null }] } }
    const w = await open()
    await openFile(w)
    await click(w, 'Send failing checks to the agent')
    const before = reads()
    await w.setProps({ task: { ...task, title: 'Renamed' } })
    await tab(w, 'Overview')!.trigger('click')
    await w.setProps({ task: { ...task } })
    await flushPromises()
    expect(reads()).toBe(before)
    expect(w.get('[data-testid="task-checks-chip"]').text()).toBe('1 of 1 checks failed')
    expect(w.get<HTMLInputElement>('[data-testid="request-changes"] input[type="checkbox"]').element.checked).toBe(true)
  })

  it.each([['Merge into main', 'merge'], ['Open pull request', 'pull-request']])('is what "%s" acts on; new commits are named first', async (label, action) => {
    posts[action] = () => Response.json({})
    const w = await open()
    changes = makeChanges({ head: 'b2' })
    await reloadBehind(w)
    await click(w, label)
    expect(sent).toEqual([])
    expect(w.get('[data-testid="outcome-failure"]').text()).toContain('The branch has new commits since you looked')
    await click(w, label)
    expect(sent.map(s => s.body)).toEqual([{ expectedHead: 'b2' }])
  })

  it('is the new one once the Changes tab was opened', async () => {
    posts.merge = () => Response.json({})
    const w = await open()
    changes = makeChanges({ head: 'b2' })
    await reloadBehind(w)
    await openChanges(w)
    await click(w, 'Merge into main')
    expect(sent.map(s => s.body)).toEqual([{ expectedHead: 'b2' }])
  })

  it('says that a missing worktree folder is not in the recovery copy', async () => {
    task = makeTask({ worktreePath: '/wt/my-task' })
    changes = makeChanges({ hasWorktree: false })
    const w = await open()
    await click(w, 'Discard…')
    const panel = w.get('[data-testid="discard-panel"]').text()
    expect(panel).toContain('The worktree folder is missing')
    expect(panel).not.toContain('and the uncommitted files')
  })

  it('stays in the open discard panel until the server says it is outdated', async () => {
    const w = await open()
    await click(w, 'Discard…')
    changes = makeChanges({ head: 'b2', revision: 'dd', commits: [{ sha: 'b2', subject: 'more' }, { sha: 'bb', subject: 'work' }] })
    await reloadBehind(w)
    expect(w.get('[data-testid="discard-panel"]').text()).toContain('with 1 commit.')
    posts.discard = () => Response.json({ error: 'stale', code: 'stale' }, { status: 409 })
    await click(w, 'Discard this work')
    expect(sent.map(s => s.body)).toEqual([{ expectedHead: 'bb', expectedRevision: 'cc' }])
    expect(w.get('[data-testid="discard-panel"]').text()).toContain('with 2 commits.')
    await click(w, 'Discard this work')
    expect(sent[1].body).toEqual({ expectedHead: 'b2', expectedRevision: 'dd' })
  })

  it('leaves an open comment field alone when a task event arrives', async () => {
    task = makeTask({ currentStage: 'implementation', latestStageRunStatus: 'running' })
    const w = await open()
    await openFile(w)
    await w.get('[data-line="new:3"]').trigger('click')
    await flushPromises()
    await w.get('textarea[aria-label="Comment on line 3"]').setValue('half a thou')
    changes = makeChanges({ revision: 'dd' })
    patch.patch = PATCH.replace(' one\n', '+zero\n one\n').replace('+1,3', '+1,4')
    await w.setProps({ task: { ...task } })
    await flushPromises()
    const field = w.get<HTMLTextAreaElement>('textarea[aria-label="Comment on line 3"]').element
    expect(field.value).toBe('half a thou')
    expect(document.activeElement).toBe(field)
  })
})

describe('work whose start is not known', () => {
  it('is not said to have no commits', async () => {
    changes = makeChanges({ base: null, commits: [], reason: 'The branch old no longer exists. Only uncommitted changes are shown.' })
    const w = await open()
    await click(w, 'Discard…')
    expect(w.get('[data-testid="discard-panel"]').text()).toContain('with all its commits')
    await openChanges(w)
    expect(w.text()).not.toContain('0 commits')
    expect(w.get('[data-testid="task-changes"]').text()).toContain('The branch old no longer exists.')

    changes = makeChanges({ base: null, commits: [] })
    await click(w, 'Refresh')
    expect(w.get('[data-testid="task-changes"]').text()).toContain('only uncommitted changes are shown')
  })
})

describe('a comment still open in its field', () => {
  async function type(w: Modal, line: string, text: string): Promise<void> {
    await w.get(`[data-line="${line}"]`).trigger('click')
    await w.findAll('textarea[aria-label^="Comment on"]').at(-1)!.setValue(text)
  }

  it('is counted and sent, an empty one is not', async () => {
    const w = await open()
    await openFile(w)
    await comment(w, 'new:1', 'saved one')
    await type(w, 'new:2', ' still open ')
    await w.get('[data-line="new:3"]').trigger('click')
    expect(tab(w, 'Changes')!.text()).toBe('Changes (2)')
    await click(w, 'Request changes')
    expect(w.get('[data-testid="request-changes"]').text()).toContain('2 line comments will be sent')
    posts['follow-up'] = () => Response.json({}, { status: 202 })
    await w.get('[data-testid="request-changes"]').trigger('submit')
    await flushPromises()
    expect(sent[0].body.comments.map((c: any) => c.text)).toEqual(['saved one', 'still open'])
    expect(localStorage.getItem('task-comments:t1')).toBeNull()
  })

  it('survives a reload of the page and is still open then', async () => {
    const w = await open()
    await openFile(w)
    await type(w, 'new:2', 'half a thou')
    const kept = localStorage.getItem('task-comments:t1')!
    w.unmount()
    localStorage.setItem('task-comments:t1', kept)

    const again = await open()
    await openChanges(again)
    expect(again.get<HTMLTextAreaElement>('textarea[aria-label="Comment on line 2"]').element.value).toBe('half a thou')
    await click(again, 'Save')
    expect(stored()).toMatchObject([{ text: 'half a thou' }])
    expect(stored()[0]).not.toHaveProperty('draft')
  })

  it('sends the saved text when its field was emptied, and gives it back on Cancel', async () => {
    const w = await open()
    await openFile(w)
    await comment(w, 'new:1', 'saved')
    await click(w, 'Edit')
    await w.get('textarea[aria-label="Comment on line 1"]').setValue('')
    expect(tab(w, 'Changes')!.text()).toBe('Changes (1)')
    await click(w, 'Cancel')
    expect(w.get('[data-testid="diff-comment"]').text()).toContain('saved')
  })

  it('keeps text and focus when the run ends and its line moves', async () => {
    task = makeTask({ currentStage: 'implementation', latestStageRunStatus: 'running' })
    const w = await open()
    await openFile(w)
    await type(w, 'new:3', 'half a thou')
    changes = makeChanges({ revision: 'dd' })
    patch.patch = PATCH.replace(' one\n', '+zero\n one\n').replace('+1,3', '+1,4')
    await w.setProps({ task: { ...task, latestStageRunStatus: 'failed' } })
    await flushPromises()
    const field = w.get<HTMLTextAreaElement>('[data-testid="diff-detached"] textarea').element
    expect(field.value).toBe('half a thou')
    expect(document.activeElement).toBe(field)
  })

  it('is not lost to a write from another tab of this browser', async () => {
    const w = await open()
    await openFile(w)
    await w.get('[data-line="new:3"]').trigger('click')
    localStorage.setItem('task-comments:t1', JSON.stringify({ message: 'from there', comments: [] }))
    window.dispatchEvent(new StorageEvent('storage', { key: 'task-comments:t1' }))
    await flushPromises()
    expect(w.find('textarea[aria-label="Comment on line 3"]').exists()).toBe(true)
  })
})

describe('a message begun earlier', () => {
  beforeEach(() => localStorage.setItem('task-comments:t1', JSON.stringify({ message: 'begun', comments: [] })))

  it('opens its form only where changes can be requested', async () => {
    expect((await open()).find('[data-testid="request-changes"]').exists()).toBe(true)

    const gone = off('This work was discarded.')
    changes = makeChanges({ actions: { followUp: gone, merge: gone, pullRequest: gone, discard: gone }, outcome: { kind: 'discarded', branch: 'feat/my-task', target: 'main', at: '2026-12-26T12:00:00Z', recoveryRef: null, restoreCommand: null } })
    expect((await open()).find('[data-testid="request-changes"]').exists()).toBe(false)

    task = makeTask({ currentStage: 'cancelled' })
    changes = makeChanges({ actions: { ...makeChanges().actions, followUp: off('cancelled') } })
    const w = await open()
    expect(w.find('[data-testid="request-changes"]').exists()).toBe(false)
    expect(w.get('[data-testid="action-reason"]').element.parentElement!.className).not.toContain('hidden')
  })
})

describe('an action still under way', () => {
  it('keeps everything off when the dialog is opened again', async () => {
    let finish!: (r: Response) => void
    posts['pull-request'] = () => new Promise<Response>(resolve => finish = resolve)
    const w = await open()
    await click(w, 'Open pull request')
    await w.setProps({ task: null })
    await w.setProps({ task })
    await flushPromises()
    expect(w.get('[role="status"]').text()).toContain('Pushing the branch')
    expect(w.findAll('[data-testid="task-outcome-bar"] button').every(b => b.attributes('disabled') !== undefined)).toBe(true)

    finish(Response.json(task))
    await flushPromises()
    expect(w.find('[role="status"]').exists()).toBe(false)
    expect(button(w, 'Merge into main')!.attributes('disabled')).toBeUndefined()
  })
})

describe('comments of a file that is not shown in full', () => {
  it('are listed while the file cannot be read again', async () => {
    const w = await open()
    await openFile(w)
    await comment(w, 'new:2', 'Why?')
    changes = makeChanges({ revision: 'dd' })
    const usual = fetchMock.getMockImplementation()!
    fetchMock.mockImplementation(async (input, init) => input.includes('/changes/file') ? Response.json({ error: 'git: bad object' }, { status: 500 }) : usual(input, init))
    await click(w, 'Refresh')
    fetchMock.mockImplementation(usual)
    expect(w.get('[data-testid="diff-file"]').text()).toContain('git: bad object')
    expect(w.get('[data-testid="diff-file"]').text()).toContain('Why?')
  })

  it('stand at the top of the file while their line is beyond the first 2000', async () => {
    patch.patch = `--- a/x\n+++ b/x\n@@ -0,0 +1,2100 @@\n${'+x\n'.repeat(2100)}`
    localStorage.setItem('task-comments:t1', JSON.stringify({ message: '', comments: [{ id: 'far', path: 'src/a.ts', line: 2050, side: 'new', quote: 'x', text: 'Far down', revision: 'other' }] }))
    const w = await open()
    await openChanges(w)
    const file = w.get('[data-testid="diff-file"]').element
    expect(file.querySelectorAll('[data-testid="diff-line"]')).toHaveLength(2000)
    const top = file.querySelector('[data-testid="diff-detached"]')!
    expect(top.textContent).toContain('Comment on line 2050')
    expect(top.textContent).toContain('Far down')
    expect(top.textContent).not.toContain('earlier version')

    ;[...file.querySelectorAll('button')].find(b => b.textContent!.includes('Show the remaining'))!.click()
    await flushPromises()
    expect(file.querySelector('[data-testid="diff-detached"]')).toBeNull()
    expect(file.querySelector('[data-testid="diff-comment"]')!.textContent).toContain('Far down')
  }, 60_000)
})

describe('a refusal because the work changed', () => {
  it('speaks of the current state only once it is on screen', async () => {
    let finish!: (r: Response) => void
    posts.merge = () => Response.json({ error: 'stale', code: 'stale' }, { status: 409 })
    const w = await open()
    fetchMock.mockImplementation(async (input, init) => {
      if (init?.method === 'POST')
        return posts.merge()
      return input.endsWith('/changes') ? new Promise<Response>(resolve => finish = resolve) : Response.json(task)
    })
    try {
      await click(w, 'Merge into main')
      expect(w.find('[data-testid="outcome-failure"]').exists()).toBe(false)
      expect(button(w, 'Merge into main')!.attributes('disabled')).toBeDefined()
      finish(Response.json({ error: 'git: locked' }, { status: 500 }))
      await flushPromises()
      expect(w.get('[data-testid="outcome-failure"]').text()).toContain('changed since you looked')
      expect(w.get('[data-testid="outcome-failure"]').text()).not.toContain('This is the current state')
    }
    finally {
      fetchMock.mockImplementation(server)
    }
  })
})

describe('request changes on a stopped task', () => {
  it('stays with the message when the last comment is deleted, and when the message is emptied', async () => {
    task = makeTask({ currentStage: 'self_review', latestStageRunStatus: 'failed' })
    const w = await open()
    await openFile(w)
    await comment(w, 'new:1', 'A')
    await click(w, 'Request changes')
    await w.get('[data-testid="request-changes"] textarea').setValue('Mine')
    await click(w, 'Delete')
    expect(w.get<HTMLTextAreaElement>('[data-testid="request-changes"] textarea').element.value).toBe('Mine')
    await w.get('[data-testid="request-changes"] textarea').setValue('')
    expect(w.find('[data-testid="request-changes"]').exists()).toBe(true)

    task = makeTask({ id: 't2', currentStage: 'self_review', latestStageRunStatus: 'failed' })
    await w.setProps({ task })
    await flushPromises()
    expect(w.find('[data-testid="task-outcome-bar"]').exists()).toBe(false)
  })

  it.each(['failed', 'awaiting_user', 'requeued', 'rate_limited'] as const)('is offered for a run that is %s', async (latestStageRunStatus) => {
    localStorage.setItem('task-comments:t1', JSON.stringify({ message: 'Mine', comments: [] }))
    task = makeTask({ currentStage: 'implementation', latestStageRunStatus })
    expect((await open()).find('[data-testid="task-outcome-bar"]').exists()).toBe(true)
  })
})
