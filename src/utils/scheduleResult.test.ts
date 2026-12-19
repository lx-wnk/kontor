import type { PipelineStage, StageRunStatus } from '@/types'
import { describe, expect, it } from 'vitest'
import { scheduleLastResult } from './scheduleResult'

const task = (currentStage: PipelineStage, latestStageRunStatus: StageRunStatus | null = null) => ({ currentStage, latestStageRunStatus })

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
    expect(scheduleLastResult('2026-01-01T00:00:00Z', undefined)).toEqual({ tone: 'idle', label: 'Ran' })
  })
})
