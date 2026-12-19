import type { PipelineTask } from '@/types'

export interface ScheduleResult {
  tone: 'working' | 'waiting' | 'error' | 'idle'
  label: string
  title?: string
}

const RUNNING_STAGES = new Set<PipelineTask['currentStage']>(['implementation', 'self_review', 'finalization'])

/** The last-result pill of a schedule row, read from the task its last firing created (undefined when that task is not loaded). */
export function scheduleLastResult(
  lastRunAt: string | null | undefined,
  task: Pick<PipelineTask, 'currentStage' | 'latestStageRunStatus' | 'needsUser'> | undefined,
): ScheduleResult {
  if (!lastRunAt)
    return { tone: 'idle', label: 'Never run' }
  if (!task)
    return { tone: 'idle', label: 'Ran', title: 'Result unknown' }
  if (task.currentStage === 'cancelled')
    return { tone: 'idle', label: 'Stopped' }
  if (task.latestStageRunStatus === 'failed')
    return { tone: 'error', label: 'Failed' }
  if (task.currentStage === 'done')
    return { tone: 'working', label: 'Succeeded' }
  // Gold, and a word: the run waits on the user.
  if (task.currentStage === 'on_hold' || task.needsUser)
    return { tone: 'waiting', label: 'Needs you' }
  if (RUNNING_STAGES.has(task.currentStage) || task.latestStageRunStatus === 'running')
    return { tone: 'working', label: 'Running' }
  return { tone: 'idle', label: 'Waiting' }
}
