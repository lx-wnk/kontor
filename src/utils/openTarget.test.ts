import type { Agent, PipelineTask } from '@/types'
import { afterEach, describe, expect, it } from 'vitest'
import { openKeyFromUrl, openPlaceOf, parseOpenKey, takeOpenKey } from './openTarget'

const task = (over: Partial<PipelineTask>) => ({ id: 't1', currentStage: 'implementation', latestStageRunStatus: 'awaiting_user', ...over }) as PipelineTask
const agent = (over: Partial<Agent> = {}) => ({ sessionId: 's1', pipelineTaskId: 't1', status: 'waiting', ...over }) as Agent

describe('openPlaceOf', () => {
  it.each([
    ['a refinement in its chat', task({ currentStage: 'backlog' }), [agent()], 'chat'],
    ['a permission of a backlog task where it can be granted', task({ currentStage: 'backlog', hasPendingPermissions: true }), [], 'task'],
    ['a plan in its review', task({ currentStage: 'plan_review' }), [agent()], 'plan'],
    ['a stopped run in its live session', task({}), [agent()], 'session'],
    ['a stopped run in the session the task names', task({ activeSessionId: 's9' }), [agent({ sessionId: 's9', pipelineTaskId: undefined })], 'session'],
    ['a stopped run without a session in the task', task({}), [agent({ status: 'finished' }), agent({ pipelineTaskId: 't2' })], 'task'],
    ['a failed run in the task, which has Retry', task({ latestStageRunStatus: 'failed' }), [agent()], 'task'],
    ['a finished task in the task', task({ currentStage: 'done' }), [agent()], 'task'],
  ])('answers %s', (_, t, agents, place) => {
    expect(openPlaceOf(t, agents).place).toBe(place)
  })
})

describe('notification keys', () => {
  afterEach(() => history.replaceState(null, '', '/'))

  it('name a task or a session, or nothing', () => {
    expect(['task:a', 'failed:a', 'finished:a', 'session:s-1', 'capability:x', 'task:', ''].map(k => parseOpenKey(k))).toEqual([
      { kind: 'task', id: 'a' },
      { kind: 'task', id: 'a' },
      { kind: 'task', id: 'a' },
      { kind: 'session', id: 's-1' },
      null,
      null,
      null,
    ])
  })

  it('are read from a link, and taken once from the address without the rest of it', () => {
    expect(openKeyFromUrl('/?open=task%3Aa')).toBe('task:a')
    history.replaceState(null, '', '/?shell=desktop&open=task%3Aa#pair=x')
    expect(takeOpenKey()).toBe('task:a')
    expect(location.search + location.hash).toBe('?shell=desktop#pair=x')
    expect(takeOpenKey()).toBeNull()
  })
})
