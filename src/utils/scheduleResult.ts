import type { PipelineTask } from '@/types'

export interface ScheduleResult {
  tone: 'working' | 'error' | 'idle'
  label: string
}

/** The last-result pill of a schedule row, read from the task its last firing created (undefined when that task is no longer loaded). */
export function scheduleLastResult(
  lastRunAt: string | null | undefined,
  task: Pick<PipelineTask, 'currentStage' | 'latestStageRunStatus'> | undefined,
): ScheduleResult {
  if (!lastRunAt)
    return { tone: 'idle', label: 'Never run' }
  if (!task)
    return { tone: 'idle', label: 'Ran' }
  if (task.currentStage === 'cancelled')
    return { tone: 'idle', label: 'Stopped' }
  if (task.latestStageRunStatus === 'failed')
    return { tone: 'error', label: 'Failed' }
  if (task.currentStage === 'done')
    return { tone: 'working', label: 'Succeeded' }
  return { tone: 'working', label: 'Running' }
}
