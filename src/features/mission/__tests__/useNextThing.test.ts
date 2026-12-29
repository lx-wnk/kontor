import type { PermissionItem } from '@/composables/usePendingPermissions'
import type { PendingCapabilityDecision } from '@/sdk.generated'
import type { Agent, PermissionRequest, PipelineTask } from '@/types'
import { describe, expect, it } from 'vitest'
import { bandAgents } from '@/composables/needsYouPlacement'
import { visibleNextThings } from '../composables/useAttentionMarks'
import { KIND_RANK, outcomeKey, rankNextThings, WHY } from '../composables/useNextThing'

function task(id: string, over: Partial<PipelineTask> = {}): PipelineTask {
  return { id, slug: id, title: `task ${id}`, currentStage: 'implementation', cwd: '/repo', ...over } as PipelineTask
}

function req(id: string, at: string, over: Partial<PermissionRequest> = {}): PermissionRequest {
  return { id, stageRunId: 'run', tool: 'Bash', pattern: 'task lint', requestedAt: at, resolvedAt: null, outcome: null, ...over } as PermissionRequest
}

function item(taskId: string, requests: PermissionRequest[]): PermissionItem {
  return { taskId, title: `task ${taskId}`, projectName: 'Dashboard', cwd: '/repo/dashboard', routineId: null, requests }
}

function agent(pid: number, over: Partial<Agent> = {}): Agent {
  return {
    pid,
    sessionId: `s-${pid}`,
    projectName: 'Dashboard',
    pendingQuestion: null,
    pendingConfirm: null,
    ...over,
  } as unknown as Agent
}

const colourQuestion = {
  header: 'Colour',
  question: 'Which colour should the report use?',
  multiSelect: false,
  options: [{ index: 1, label: 'Red', description: '' }, { index: 2, label: 'Blue', description: '' }],
  typeSomethingIndex: 3,
  chatAboutIndex: 4,
}

describe('rankNextThings', () => {
  it('keeps the mails of one mailbox together, the longest waiting mailbox first', () => {
    const mail = (id: string, application: string, requestedAt: string) => ({ id, taskId: 't1', application, draftRef: {}, status: 'pending' as const, content: { to: 'a@example.com' }, requestedAt })
    const out = rankNextThings([], [], [], [], [
      mail('w2', 'work', '2026-12-26T11:00:00Z'),
      mail('p', 'private', '2026-12-26T10:00:00Z'),
      mail('w1', 'work', '2026-12-26T09:00:00Z'),
    ])
    expect(out.map(t => t.key)).toEqual(['mail:w1', 'mail:w2', 'mail:p'])
  })

  it('lists a mail in place of the task that waits with it', () => {
    const mail = { id: 'm1', taskId: 't1', application: 'mail', draftRef: {}, status: 'pending' as const, content: { to: 'a@example.com', subject: 'Offer' }, requestedAt: '2026-12-26T09:00:00Z' }
    const out = rankNextThings([], [task('t1', { needsUser: true, latestStageRunStatus: 'awaiting_user', waitReason: 'Awaiting mail approval' })], [], [], [mail])
    expect(out).toEqual([expect.objectContaining({ kind: 'mail', key: 'mail:m1', since: mail.requestedAt, taskId: 't1', title: 'Send “Offer” to a@example.com?', mail })])
    expect(bandAgents([agent(1, { pipelineTaskId: 't1' } as Partial<Agent>)], out)).toEqual([])
  })

  // The whole point of the centre: a stopped agent outranks a decision that
  // nothing is waiting on.
  it('puts a blocked permission ahead of a plan waiting for approval', () => {
    const out = rankNextThings(
      [item('a', [req('r1', '2026-09-18T12:00:00Z')])],
      [task('a'), task('b', { currentStage: 'plan_review', latestStageRunStatus: 'awaiting_user' })],
    )
    expect(out.map(n => n.kind)).toEqual(['permission', 'plan'])
    expect(out[0].taskId).toBe('a')
  })

  // Without this a trickle of new requests starves the oldest one.
  it('serves the longest wait first within one kind', () => {
    const out = rankNextThings(
      [item('a', [req('new', '2026-09-18T12:00:00Z')]), item('b', [req('old', '2026-09-18T09:00:00Z')])],
      [task('a'), task('b')],
    )
    expect(out.map(n => n.request?.id)).toEqual(['old', 'new'])
  })

  it('names the request by tool and pattern, which is the headline', () => {
    const out = rankNextThings([item('a', [req('r1', '2026-09-18T12:00:00Z')])], [task('a')])
    expect(out[0].title).toBe('Bash(task lint)')
    expect(out[0].why).toContain('stopped until you answer')
  })

  // The centre's empty state promises agents will interrupt there. An agent
  // holding a question on its terminal was not surfaced at all, so the promise
  // was false exactly when it mattered.
  it('surfaces an agent that is waiting on an answer', () => {
    const out = rankNextThings([], [], [agent(4711, { pendingQuestion: colourQuestion as never })])
    expect(out.map(n => n.kind)).toEqual(['question'])
    expect(out[0].pid).toBe(4711)
    expect(out[0].title).toBe('Which colour should the report use?')
    expect(out[0].why).toContain('cannot go on until you reply')
  })

  // A multi-question flow ends on the review/submit screen. Leaving it out
  // would let the centre fall silent at the last step of the flow it surfaced.
  it('surfaces the review screen that closes a question flow', () => {
    const confirm = { header: 'Ready to submit?', options: [{ index: 1, label: 'Submit', description: '' }] }
    const out = rankNextThings([], [], [agent(4712, { pendingConfirm: confirm as never })])
    expect(out.map(n => n.kind)).toEqual(['question'])
    expect(out[0].confirm).toBeTruthy()
    expect(out[0].question).toBeUndefined()
  })

  // A question held over ACP or the hook has no pid-bound terminal modal; the
  // item carries the held call so the card can answer it by id.
  it('surfaces a question the session holds open for an answer here', () => {
    const held = { id: 'h1', source: 'acp', requestedAt: '2026-09-18T12:00:00Z', questions: [{ question: 'Which database?', multiSelect: false, options: [] }] }
    const out = rankNextThings([], [], [agent(4714, { sessionId: 's9', heldQuestion: held })])
    expect(out.map(n => n.kind)).toEqual(['question'])
    expect(out[0].heldQuestion?.id).toBe('h1')
    expect(out[0].title).toBe('Which database?')
    expect(out[0].key).toBe('question:s9')
  })

  it('leaves an agent with nothing on screen out', () => {
    expect(rankNextThings([], [], [agent(4713)])).toEqual([])
  })

  // A permission blocks a tool call already in flight; a question blocks the
  // turn around it; a plan blocks nothing until a human looks.
  it('orders permission, then question, then plan', () => {
    const out = rankNextThings(
      [item('a', [req('r1', '2026-09-18T12:00:00Z')])],
      [task('a'), task('b', { currentStage: 'plan_review', latestStageRunStatus: 'awaiting_user' })],
      [agent(4711, { pendingQuestion: colourQuestion as never })],
    )
    expect(out.map(n => n.kind)).toEqual(['permission', 'question', 'plan'])
  })

  it('is empty when nothing is blocked and nothing waits for approval', () => {
    expect(rankNextThings([], [task('a'), task('b')])).toHaveLength(0)
  })

  // A kind that forgets its place sorts as undefined and lands anywhere.
  it('gives every kind a distinct place in the order', () => {
    const ranks = Object.values(KIND_RANK)
    expect(new Set(ranks).size).toBe(ranks.length)
  })

  it('ranks a pending capability decision after questions and before plans', () => {
    const decision: PendingCapabilityDecision = { id: 'd1', capability: 'net.fetch', value: 'api.github.com', context: 'routine:nightly', reason: 'not granted', requestedAt: '2026-09-22T10:00:00Z' }
    const planTask = task('t-plan', { currentStage: 'plan_review', latestStageRunStatus: 'awaiting_user' })
    const ranked = rankNextThings([], [planTask], [], [decision])
    expect(ranked.map(n => n.kind)).toEqual(['capability', 'plan'])
    expect(ranked[0]).toMatchObject({ kind: 'capability', decision, why: WHY.capability })
  })

  // Pushed newest-first, capability items still serve the longest wait first, same as permissions.
  it('ranks several capability decisions oldest-first regardless of push order', () => {
    const newer: PendingCapabilityDecision = { id: 'd-new', capability: 'net.fetch', value: 'api.github.com', context: 'routine:nightly', reason: 'not granted', requestedAt: '2026-09-22T12:00:00Z' }
    const older: PendingCapabilityDecision = { id: 'd-old', capability: 'fs.write', value: '/tmp/out', context: 'routine:nightly', reason: 'not granted', requestedAt: '2026-09-22T09:00:00Z' }
    const ranked = rankNextThings([], [], [], [newer, older])
    expect(ranked.map(n => n.decision?.id)).toEqual(['d-old', 'd-new'])
  })

  it('excludes blocked plan_review tasks from the result', () => {
    const out = rankNextThings(
      [],
      [task('blocked-plan', { currentStage: 'plan_review', isBlocked: true })],
    )
    expect(out.filter(n => n.kind === 'plan')).toHaveLength(0)
  })

  it('excludes unsatisfiable plan_review tasks from the result', () => {
    const out = rankNextThings(
      [],
      [task('unsat-plan', { currentStage: 'plan_review', isUnsatisfiable: true })],
    )
    expect(out.filter(n => n.kind === 'plan')).toHaveLength(0)
  })

  it('still includes plan_review tasks awaiting approval', () => {
    const out = rankNextThings(
      [],
      [task('ok-plan', { currentStage: 'plan_review', latestStageRunStatus: 'awaiting_user' })],
    )
    expect(out.filter(n => n.kind === 'plan')).toHaveLength(1)
    expect(out[0].taskId).toBe('ok-plan')
  })

  it('excludes plan_review tasks whose run is not yet awaiting_user', () => {
    // A plan task whose run is still generating (running) should not appear —
    // there is nothing for the operator to approve yet.
    const out = rankNextThings(
      [],
      [task('generating-plan', { currentStage: 'plan_review', latestStageRunStatus: 'running' })],
    )
    expect(out.filter(n => n.kind === 'plan')).toHaveLength(0)
  })

  it('puts a session held by a terminal picker after questions and before capability decisions', () => {
    const decision: PendingCapabilityDecision = { id: 'd1', capability: 'net.fetch', value: 'x', context: 'c', reason: 'r', requestedAt: '2026-09-22T10:00:00Z' }
    const ranked = rankNextThings([], [], [
      agent(7, { awaitingTerminalDialog: true, terminalAttachable: true }),
      agent(8, { pendingQuestion: colourQuestion }),
    ], [decision])
    expect(ranked.map(n => n.kind)).toEqual(['question', 'dialog', 'capability'])
    expect(ranked[1]).toMatchObject({ kind: 'dialog', pid: 7, terminalAttachable: true, why: WHY.dialog })
  })

  describe('item keys and watermarks', () => {
    it('keys a permission request by id and stamps requestedAt', () => {
      const out = rankNextThings([item('a', [req('r1', '2026-11-19T10:00:00Z')])], [task('a')])
      expect(out[0]).toMatchObject({ key: 'permission:r1', since: '2026-11-19T10:00:00Z' })
    })

    it('keys a question by session and stamps lastActivity', () => {
      const out = rankNextThings([], [], [agent(1, { sessionId: 's1', pendingQuestion: colourQuestion, lastActivity: '2026-11-19T10:01:00Z' })])
      expect(out[0]).toMatchObject({ kind: 'question', key: 'question:s1', since: '2026-11-19T10:01:00Z', sessionId: 's1' })
    })

    it('keys a plan by task and stamps updatedAt', () => {
      const out = rankNextThings([], [task('t1', { currentStage: 'plan_review', latestStageRunStatus: 'awaiting_user', updatedAt: '2026-11-19T09:00:00Z' })])
      expect(out[0]).toMatchObject({ key: 'plan:t1', since: '2026-11-19T09:00:00Z' })
    })

    it('keys a capability decision by id and stamps requestedAt', () => {
      const decision: PendingCapabilityDecision = { id: 'd1', capability: 'net.fetch', value: 'x', context: 'c', reason: 'r', requestedAt: '2026-11-19T08:00:00Z' }
      const out = rankNextThings([], [], [], [decision])
      expect(out[0]).toMatchObject({ key: 'capability:d1', since: '2026-11-19T08:00:00Z' })
    })

    it('keys a terminal dialog by session', () => {
      const out = rankNextThings([], [], [agent(2, { sessionId: 'sd', awaitingTerminalDialog: true, lastActivity: '2026-11-19T10:02:00Z' })])
      expect(out[0]).toMatchObject({ kind: 'dialog', key: 'dialog:sd', since: '2026-11-19T10:02:00Z' })
    })
  })

  describe('failed and finished agents', () => {
    it('surfaces an idle agent that waits for the next instruction as finished', () => {
      const out = rankNextThings([], [], [agent(3, { sessionId: 's2', status: 'active', working: false, lastActivity: '2026-11-19T10:03:00Z', lastOutput: 'done' })])
      expect(out).toHaveLength(1)
      expect(out[0]).toMatchObject({ kind: 'finished', key: 'finished:s2', since: '2026-11-19T10:03:00Z', sessionId: 's2', pid: 3, title: 'done', why: WHY.finished })
    })

    it('surfaces a finished-status agent as finished', () => {
      const out = rankNextThings([], [], [agent(4, { sessionId: 's3', status: 'finished' })])
      expect(out[0]).toMatchObject({ kind: 'finished', key: 'finished:s3', title: 'Finished' })
    })

    // After /clear and in a fresh fork the session reports that no turn runs, but it has not done anything yet.
    it('announces no finish of a conversation Claude has not answered in', () => {
      const idle = { sessionId: 's4', status: 'active' as const, working: false, statusReported: true, lastActivity: '2026-11-19T10:03:00Z' }
      const usage = { inputTokens: 0, outputTokens: 0, cacheCreationTokens: 0, cacheReadTokens: 0 }
      const keys = (over: Partial<Agent>) => rankNextThings([], [], [agent(4, { ...idle, conversationTurns: 0, tokenUsage: usage, ...over })]).map(n => n.key)
      expect(keys({})).toEqual([])
      // A long answer pushes its turn out of the part of the log that is counted.
      expect(keys({ tokenUsage: { ...usage, outputTokens: 5 } })).toEqual(['finished:s4'])
      expect(keys({ conversationTurns: 1 })).toEqual(['finished:s4'])
    })

    it('surfaces a run with an error as failed', () => {
      const out = rankNextThings([], [], [agent(5, { sessionId: 's4', status: 'active', working: true, errorState: 'rate_limited' })])
      expect(out[0]).toMatchObject({ kind: 'failed', key: 'failed:s4', title: 'Rate limited', why: WHY.failed })
    })

    it('uses the question alone when an agent has both a question and an error', () => {
      const out = rankNextThings([], [], [agent(6, { sessionId: 's5', pendingQuestion: colourQuestion, errorState: 'rate_limited' })])
      expect(out.map(n => n.key)).toEqual(['question:s5'])
    })

    it('orders one of each kind by rank', () => {
      const decision: PendingCapabilityDecision = { id: 'd1', capability: 'net.fetch', value: 'x', context: 'c', reason: 'r', requestedAt: '2026-11-19T08:00:00Z' }
      const out = rankNextThings(
        [item('a', [req('r1', '2026-11-19T10:00:00Z')])],
        [task('t1', { currentStage: 'plan_review', latestStageRunStatus: 'awaiting_user' })],
        [
          agent(10, { sessionId: 'f', status: 'active', working: false }),
          agent(11, { sessionId: 'x', status: 'active', working: true, errorState: 'rate_limited' }),
          agent(12, { sessionId: 'd', awaitingTerminalDialog: true }),
          agent(13, { sessionId: 'q', pendingQuestion: colourQuestion }),
        ],
        [decision],
      )
      expect(out.map(n => n.kind)).toEqual(['permission', 'question', 'dialog', 'capability', 'plan', 'failed', 'finished'])
    })

    it('keeps one item per key, the one with the latest since', () => {
      const out = rankNextThings([], [], [
        agent(1, { sessionId: 'same', status: 'finished', lastActivity: '2026-11-19T10:00:00Z' }),
        agent(2, { sessionId: 'same', status: 'finished', lastActivity: '2026-11-19T11:00:00Z' }),
      ])
      expect(out).toHaveLength(1)
      expect(out[0]).toMatchObject({ key: 'finished:same', pid: 2, since: '2026-11-19T11:00:00Z' })
    })

    it('orders failed and finished items by how long they waited', () => {
      const out = rankNextThings([], [], [
        agent(1, { sessionId: 'new', status: 'finished', lastActivity: '2026-11-19T11:00:00Z' }),
        agent(2, { sessionId: 'old', status: 'finished', lastActivity: '2026-11-19T09:00:00Z' }),
      ])
      expect(out.map(n => n.key)).toEqual(['finished:old', 'finished:new'])
    })

    it('builds outcome keys with the same function the ranking uses', () => {
      expect(outcomeKey('failed', 's9')).toBe('failed:s9')
    })
  })

  describe('pipeline tasks that wait or failed', () => {
    const at = '2026-12-26T09:00:00Z'
    const kinds = (tasks: PipelineTask[], agents: Agent[] = [], items: PermissionItem[] = []) => rankNextThings(items, tasks, agents).map(n => n.key)

    it('lists a failed task with its reason, the time it failed and the retry the server offers', () => {
      const out = rankNextThings([], [task('t1', {
        needsUser: true,
        latestStageRunStatus: 'failed',
        failReason: 'finalization: git push failed',
        needsUserSince: at,
        updatedAt: '2026-12-26T08:00:00Z',
        availableActions: [{ action: 'retry', enabled: true, primary: true }],
      })])
      expect(out).toHaveLength(1)
      expect(out[0]).toMatchObject({ kind: 'task_failed', key: 'task:t1', since: at, taskId: 't1', title: 'task t1', detail: 'Failed: finalization: git push failed', action: 'retry', stage: 'Implementation', projectName: 'Repo' })
    })

    it('lists a task that waits for input with the reason in words and resume', () => {
      const out = rankNextThings([], [task('t1', {
        needsUser: true,
        latestStageRunStatus: 'awaiting_user',
        waitReason: 'review cycle limit (3) reached',
        availableActions: [{ action: 'resume', enabled: true, primary: true }, { action: 'retry', enabled: false, primary: false }],
      })])
      expect(out[0]).toMatchObject({ kind: 'task_waiting', detail: 'Needs input: review cycle limit (3) reached', action: 'resume' })
    })

    it('lists a held task and one whose dependency can never be met', () => {
      const out = rankNextThings([], [
        task('held', { needsUser: true, currentStage: 'on_hold' }),
        task('stuck', { currentStage: 'ready', isUnsatisfiable: true, blockingUpstreams: [{ slug: 'up', stage: 'cancelled', unsatisfiable: true }] }),
      ])
      expect(out.map(n => [n.key, n.detail, n.action])).toEqual([['task:held', 'Paused until you resume it', undefined], ['task:stuck', 'Unsatisfiable: up (cancelled)', undefined]])
    })

    it('leaves out tasks that go on by themselves and closed ones', () => {
      expect(kinds([
        task('run', { latestStageRunStatus: 'running' }),
        task('limit', { latestStageRunStatus: 'rate_limited' }),
        task('blocked', { isBlocked: true }),
        task('done', { currentStage: 'done', isUnsatisfiable: true }),
        task('cancelled', { currentStage: 'cancelled', needsUser: true }),
      ])).toEqual([])
    })

    it('lists a task once: a listed permission, plan or question stands for it', () => {
      const waiting = { needsUser: true, latestStageRunStatus: 'awaiting_user' } as const
      expect(kinds([task('p', { ...waiting, hasPendingPermissions: true })], [], [item('p', [req('r1', at)])])).toEqual(['permission:r1'])
      expect(kinds([task('plan', { ...waiting, currentStage: 'plan_review' })])).toEqual(['plan:plan'])
      expect(kinds([task('q', waiting)], [agent(1, { pipelineTaskId: 'q', pendingQuestion: colourQuestion } as Partial<Agent>)])).toEqual(['question:s-1'])
    })

    it('lists a task and its agent once, but keeps an agent whose task needs nothing', () => {
      const failed = task('t1', { needsUser: true, latestStageRunStatus: 'failed' })
      const own = agent(1, { pipelineTaskId: 't1', status: 'finished' } as Partial<Agent>)
      const other = agent(2, { pipelineTaskId: 't2', status: 'finished' } as Partial<Agent>)
      expect(kinds([failed, task('t2')], [own, other])).toEqual(['task:t1'])
    })

    it('has one row for a finished task, not one per agent of its stages', () => {
      const of = (pid: number, over: object) => agent(pid, { pipelineTaskId: 't1', lastActivity: '2026-01-01T00:00:00Z', ...over } as Partial<Agent>)
      const agents = [of(1, { status: 'finished' }), of(2, { errorState: 'rate_limited' }), of(3, { status: 'finished', lastActivity: '2099-01-01T00:00:00Z' })]
      const out = rankNextThings([], [task('t1', { currentStage: 'done', title: 'Add search' })], agents)
      expect(out).toHaveLength(1)
      expect(out[0]).toMatchObject({ kind: 'finished', key: 'finished:t1', taskId: 't1', title: 'Add search', since: '2099-01-01T00:00:00Z' })
      expect(out[0].sessionId).toBeUndefined()
      expect(kinds([task('t1', { currentStage: 'cancelled' })], agents)).toEqual([])
    })

    it('lists a finished task whose pull request needs the user, with the reason', () => {
      const out = rankNextThings([], [task('t1', { currentStage: 'done', needsUser: true, waitReason: 'The checks still fail.' })], [agent(1, { pipelineTaskId: 't1', status: 'finished' } as Partial<Agent>)])
      expect(out).toHaveLength(1)
      expect(out[0]).toMatchObject({ kind: 'task_waiting', key: 'task:t1', detail: 'The checks still fail.' })
    })

    // The requests are fetched per task; until they are here, the task itself says that it waits.
    it('lists a task whose permission requests are not loaded', () => {
      const out = rankNextThings([], [task('p', { needsUser: true, hasPendingPermissions: true, latestStageRunStatus: 'awaiting_user' })])
      expect(out[0]).toMatchObject({ kind: 'task_waiting', key: 'task:p', detail: 'Needs permission' })
    })

    it('lists a failed scheduled job, but only its newest ended run', () => {
      const job = (id: string, createdAt: string, over: Partial<PipelineTask>) => task(id, { kind: 'job', routineId: 'r', currentStage: 'job' as never, createdAt, ...over })
      const failed = { needsUser: true, latestStageRunStatus: 'failed' } as const
      expect(rankNextThings([], [job('a', at, failed)])[0]).toMatchObject({ kind: 'task_failed', stage: 'Scheduled run' })
      expect(kinds([job('a', at, failed), job('b', '2026-12-26T10:00:00Z', failed)])).toEqual(['task:b'])
      expect(kinds([job('a', at, failed), job('b', '2026-12-26T10:00:00Z', { currentStage: 'done' })])).toEqual([])
      expect(kinds([job('a', at, failed), job('b', '2026-12-26T10:00:00Z', { latestStageRunStatus: 'running' })])).toEqual(['task:a'])
    })

    it('uses keys the server accepts', () => {
      const out = rankNextThings([], [task('0b9f3f0e-6a51-4b0e-9d5e-2f1f5a7c0d11', { needsUser: true, latestStageRunStatus: 'failed' })])
      expect(out[0]!.key).toMatch(/^[a-z]{1,31}:[\w.-]{1,128}$/)
    })
  })

  // The request outlives the run that asked; put away, it must not hide that the run failed.
  it('moves the since of a permission when its task fails', () => {
    const asked = '2026-12-26T09:00:00Z'
    const failedAt = '2026-12-26T11:00:00Z'
    const rank = (over: Partial<PipelineTask>) => rankNextThings([item('t1', [req('r1', asked)])], [task('t1', { needsUser: true, ...over })])
    expect(rank({ latestStageRunStatus: 'awaiting_user', needsUserSince: failedAt })[0]!.since).toBe(asked)
    const failed = rank({ latestStageRunStatus: 'failed', needsUserSince: failedAt })
    expect(failed.map(n => n.key)).toEqual(['permission:r1'])
    expect(visibleNextThings(failed, new Map([['permission:r1', asked]]), null)).toEqual(failed)
  })

  describe('an agent stopped at a permission prompt', () => {
    const at = '2026-12-26T09:00:00Z'
    const held = (id: string, over = {}) => ({ id, tool: 'Bash', pattern: 'npm publish', requestedAt: at, ...over })
    const rank = (over: object, items: PermissionItem[] = [], tasks: PipelineTask[] = []) => rankNextThings(items, tasks, [agent(1, { lastActivity: '2026-12-26T08:59:00Z', ...over } as Partial<Agent>)])

    it('is one item that carries the held call', () => {
      const out = rank({ heldPermissions: [held('h1'), held('h2', { pattern: 'ls', requestedAt: '2026-12-26T09:01:00Z' })] })
      expect(out).toHaveLength(1)
      expect(out[0]).toMatchObject({ kind: 'blocked', key: 'blocked:s-1', sessionId: 's-1', title: 'Bash(npm publish)', detail: '1 more call waits after this one.', since: '2026-12-26T09:01:00Z' })
      expect(out[0]!.held?.id).toBe('h1')
    })

    it('marks a cut title; the card itself shows the whole call', () => {
      expect(rank({ heldPermissions: [held('h1', { patternElided: 12 })] })[0]).toMatchObject({ title: 'Bash(npm publish…)', detail: undefined })
    })

    it('names the tool of a terminal prompt only when the prompt is known to be about it', () => {
      const pendingToolUse = { id: 'tu1', tool: 'Bash', pattern: 'raw', patternDisplay: 'make deploy' }
      expect(rank({ awaitingTerminalPermission: true, terminalPermissionAt: at, terminalPermissionToolUseId: 'tu1', pendingToolUse })[0])
        .toMatchObject({ kind: 'blocked', title: 'Bash(make deploy)', detail: 'Answer the permission prompt in its terminal.', since: at })
      const other = rank({ awaitingTerminalPermission: true, terminalPermissionAt: at, pendingToolUse })[0]!
      expect(other.title).toBe('Permission prompt in its terminal')
      expect(other.held).toBeUndefined()
    })

    it('stays one item per agent and task', () => {
      const run = { heldPermissions: [held('h1')], pipelineTaskId: 't1' }
      expect(rank({ ...run, awaitingTerminalDialog: true }).map(n => n.kind)).toEqual(['blocked'])
      expect(rank({ ...run, pendingQuestion: colourQuestion }).map(n => n.kind)).toEqual(['question'])
      expect(rank(run, [], [task('t1', { needsUser: true, latestStageRunStatus: 'awaiting_user' })]).map(n => n.kind)).toEqual(['blocked'])
      // A stored request stands for its task, and a put-away one comes back when the agent stops again.
      const both = rank(run, [item('t1', [req('r1', '2026-12-26T08:00:00Z')])], [task('t1')])
      expect(both.map(n => [n.key, n.since])).toEqual([['permission:r1', at]])
    })

    // The server learns that a prompt opened, not that it was answered; work after it is no new prompt.
    it('stays put away while the session works on, until the next prompt', () => {
      const marks = new Map([['blocked:s-1', at]])
      const shown = (over: object) => visibleNextThings(rank({ awaitingTerminalPermission: true, ...over }), marks, null)
      expect(shown({ terminalPermissionAt: at, lastActivity: '2026-12-26T09:05:00Z' })).toEqual([])
      expect(shown({ terminalPermissionAt: '2026-12-26T09:06:00Z' })).toHaveLength(1)
    })

    // The session says itself what it waits for; one session is one item, and the one that can be answered here wins.
    it.each([
      ['a permission', { waitingFor: 'permission', awaitingTerminalPermission: true, terminalPermissionAt: at }, 'blocked:s-1'],
      ['a permission Kontor holds', { waitingFor: 'permission', awaitingTerminalPermission: true, terminalPermissionAt: at, heldPermissions: [held('h1')] }, 'blocked:s-1'],
      ['a question', { waitingFor: 'question' }, 'question:s-1'],
      ['a question read off its terminal', { waitingFor: 'question', pendingQuestion: colourQuestion }, 'question:s-1'],
      ['a question Kontor holds', { waitingFor: 'question', heldQuestion: { id: 'q', source: 'hook', questions: [], requestedAt: at } }, 'question:s-1'],
      ['another dialog', { waitingFor: 'terminal', awaitingTerminalDialog: true }, 'dialog:s-1'],
      ['a dialog next to a held question', { waitingFor: 'terminal', awaitingTerminalDialog: true, heldQuestion: { id: 'q', source: 'acp', questions: [], requestedAt: at } }, 'question:s-1'],
    ])('lists a session that reports to wait for %s once', (_, over, key) => {
      const out = rank({ status: 'waiting', working: false, statusReported: true, ...over })
      expect(out.map(n => n.key)).toEqual([key])
      expect(Boolean(out[0]!.held)).toBe('heldPermissions' in over)
    })

    // The transcript stands still while the calls of one message are answered, so lastActivity cannot tell two prompts apart.
    it.each([
      ['question', { waitingFor: 'question' }, 'question:s-1'],
      ['question read off its terminal', { waitingFor: 'question', pendingQuestion: colourQuestion }, 'question:s-1'],
      ['permission', { waitingFor: 'permission', awaitingTerminalPermission: true, terminalPermissionAt: at }, 'blocked:s-1'],
      ['dialog', { waitingFor: 'terminal', awaitingTerminalDialog: true }, 'dialog:s-1'],
    ])('shows a %s that opens after the last one was put away', (_, over, key) => {
      const marks = new Map([[key, '2026-12-26T09:00:00.120Z']])
      const shown = (waitingSince: string) => visibleNextThings(rank({ status: 'waiting', working: false, statusReported: true, lastActivity: at, ...over, waitingSince }), marks, null)
      expect(shown('2026-12-26T09:00:00.12Z')).toEqual([])
      expect(shown('2026-12-26T09:00:00.97Z').map(n => n.key)).toEqual([key])
    })

    it.each([
      ['permission', { waitingFor: 'permission', awaitingTerminalPermission: true }, { heldPermissions: [held('h1')] }],
      ['question', { waitingFor: 'question' }, { heldQuestion: { id: 'q', source: 'hook', questions: [], requestedAt: at } }],
    ])('keeps a %s put away when Kontor no longer holds it', (_, over, hold) => {
      const waits = { status: 'waiting', working: false, statusReported: true, waitingSince: '2026-12-26T09:00:00.4Z', ...over }
      const put = rank({ ...waits, ...hold })[0]!
      expect(put.held ?? put.heldQuestion).toBeTruthy()
      expect(visibleNextThings(rank(waits), new Map([[put.key, put.since]]), null)).toEqual([])
    })

    it('says that a question is in the terminal, and drops it once the session goes on', () => {
      const waits = { status: 'waiting', working: false, statusReported: true, waitingFor: 'question' }
      expect(rank(waits)[0]).toMatchObject({ kind: 'blocked', title: 'Question in its terminal', detail: 'Answer it in its terminal.', why: WHY.question })
      expect(rank({ ...waits, status: 'active', working: true, waitingFor: undefined })).toEqual([])
    })

    it('leaves out an agent that is only silent', () => {
      expect(rank({ pendingToolUse: { id: 'tu1', tool: 'Bash', pattern: 'x' } })).toEqual([])
    })
  })
})
