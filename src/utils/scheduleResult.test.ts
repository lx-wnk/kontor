import type { PipelineStage, StageRunStatus } from '@/types'
import { describe, expect, it } from 'vitest'
import { scheduleLastResult } from './scheduleResult'

const task = (currentStage: PipelineStage, latestStageRunStatus: StageRunStatus | null = null, needsUser = false) => ({ currentStage, latestStageRunStatus, needsUser })

const RAN = '2026-01-01T00:00:00Z'

describe('scheduleLastResult', () => {
  it('says Never run when the schedule has not fired', () => {
    expect(scheduleLastResult(null, undefined)).toEqual({ tone: 'idle', label: 'Never run' })
  })

  it('reads a finished task as Succeeded', () => {
    expect(scheduleLastResult('2026-01-01T00:00:00Z', task('done', 'done'))).toEqual({ tone: 'working', label: 'Succeeded' })
  })

  it('reads a failed stage run as Failed', () => {
    expect(scheduleLastResult('2026-01-01T00:00:00Z', task('implementation', 'failed'))).toEqual({ tone: 'error', label: 'Failed' })
  })

  it('reads a cancelled task as Stopped', () => {
    expect(scheduleLastResult('2026-01-01T00:00:00Z', task('cancelled', 'cancelled'))).toEqual({ tone: 'idle', label: 'Stopped' })
  })

  it('reads an unfinished task as Running', () => {
    expect(scheduleLastResult('2026-01-01T00:00:00Z', task('implementation', 'running'))).toEqual({ tone: 'working', label: 'Running' })
  })

  it('shows Ran when the task is no longer known', () => {
    expect(scheduleLastResult('2026-01-01T00:00:00Z', undefined)).toEqual({ tone: 'idle', label: 'Ran', title: 'Result unknown' })
  })

  it.each<PipelineStage>(['backlog', 'ready', 'plan_review'])('reads %s as Waiting, not Running', (stage) => {
    expect(scheduleLastResult(RAN, task(stage))).toEqual({ tone: 'idle', label: 'Waiting' })
  })

  it.each<PipelineStage>(['implementation', 'self_review', 'finalization'])('reads %s as Running', (stage) => {
    expect(scheduleLastResult(RAN, task(stage))).toEqual({ tone: 'working', label: 'Running' })
  })

  it('reads on_hold as a gold Needs you', () => {
    expect(scheduleLastResult(RAN, task('on_hold'))).toEqual({ tone: 'waiting', label: 'Needs you' })
  })

  it('reads a task flagged needsUser as Needs you', () => {
    expect(scheduleLastResult(RAN, task('plan_review', null, true))).toEqual({ tone: 'waiting', label: 'Needs you' })
  })
})
