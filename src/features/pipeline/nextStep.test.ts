import type { PipelineTask } from '@/types'
import { describe, expect, it } from 'vitest'
import { nextStepOf, otherActions } from './nextStep'

const NOTHING = { pending: 0, mails: 0, mailsKnown: true, hasSession: false, readyToApprove: false, runError: null, retryQueued: false }
const on = (...actions: string[]) => actions.map(action => ({ action, enabled: true, primary: false }))

function task(over: Partial<PipelineTask>): PipelineTask {
  return { id: 't1', currentStage: 'implementation', latestStageRunStatus: 'running', availableActions: on('cancel'), ...over } as PipelineTask
}

describe('nextStepOf', () => {
  const waiting = { latestStageRunStatus: 'awaiting_user', availableActions: on('resume', 'cancel') } as const
  it.each<[string, Partial<PipelineTask>, Partial<typeof NOTHING>, string, string[]]>([
    ['permission requests, which carry their own buttons', { ...waiting, hasPendingPermissions: true }, { pending: 2 }, 'waiting', []],
    ['a mail to approve, which carries its own buttons', { ...waiting, waitReason: 'Awaiting mail approval' }, { mails: 1, hasSession: true }, 'waiting', []],
    ['a mail that is decided', { ...waiting, waitReason: 'Awaiting mail approval' }, {}, 'idle', []],
    ['a mail that could not be loaded', { ...waiting, waitReason: 'Awaiting mail approval' }, { mailsKnown: false }, 'waiting', []],
    ['a refinement that is working', { currentStage: 'backlog', ...waiting, refineStatus: 'refining' }, {}, 'running', ['chat']],
    ['a refinement that answered', { currentStage: 'backlog', ...waiting, refineStatus: 'draft_ready' }, {}, 'waiting', ['chat']],
    ['a spec to approve', { currentStage: 'backlog', ...waiting, refineStatus: 'draft_ready' }, { readyToApprove: true }, 'waiting', ['approve_spec', 'chat']],
    ['a refinement that failed', { currentStage: 'backlog', ...waiting, refineStatus: 'failed' }, {}, 'failed', ['chat']],
    ['a plan', { currentStage: 'plan_review', ...waiting }, {}, 'waiting', ['plan']],
    ['a run that works', {}, { hasSession: true }, 'running', ['session']],
    ['a run whose work is being checked', { checkRunning: true }, { hasSession: true }, 'running', []],
    ['a run whose app is being started', { tryRunning: true }, { hasSession: true }, 'running', []],
    ['a run that waits in a live session', waiting, { hasSession: true }, 'waiting', ['session', 'resume']],
    ['a run that waits without a session', waiting, {}, 'waiting', ['resume']],
    ['a failed run', { latestStageRunStatus: 'failed', availableActions: on('retry', 'cancel') }, {}, 'failed', ['retry']],
    ['a run that is retried by itself', { latestStageRunStatus: 'rate_limited', availableActions: on('retry', 'cancel') }, { retryQueued: true }, 'idle', []],
    ['a held task', { currentStage: 'on_hold', availableActions: on('resume', 'cancel') }, {}, 'waiting', ['resume']],
    ['a task that waits for another', { latestStageRunStatus: null, isBlocked: true }, {}, 'idle', []],
    ['a stage that is done', { latestStageRunStatus: 'done', availableActions: on('advance', 'cancel') }, {}, 'waiting', ['advance']],
  ])('names the step for %s', (_, over, ctx, tone, buttons) => {
    expect(nextStepOf(task(over), { ...NOTHING, ...ctx })).toMatchObject({ tone, buttons })
  })

  it('offers only what the server allows', () => {
    expect(nextStepOf(task({ latestStageRunStatus: 'failed' }), NOTHING).buttons).toEqual([])
  })

  it('says why a run failed', () => {
    const failed = { latestStageRunStatus: 'failed' } as const
    expect(nextStepOf(task({ ...failed, failReason: 'exit 1' }), { ...NOTHING, runError: 'log' }).detail).toBe('exit 1')
    expect(nextStepOf(task(failed), { ...NOTHING, runError: 'log' }).detail).toBe('log')
  })
})

describe('otherActions', () => {
  const names = (over: Partial<PipelineTask>) => {
    const t = task(over)
    return otherActions(t, nextStepOf(t, NOTHING)).map(a => a.action)
  }

  it('lists what is allowed and not already a button', () => {
    expect(names({ latestStageRunStatus: 'failed', availableActions: [...on('retry', 'cancel'), { action: 'resume', enabled: false, primary: false }] })).toEqual(['cancel'])
  })

  it('never offers to resume a refinement, and always to cancel', () => {
    expect(names({ currentStage: 'backlog', availableActions: on('resume', 'cancel') })).toEqual(['cancel'])
    expect(names({ availableActions: undefined })).toEqual(['cancel'])
  })
})
