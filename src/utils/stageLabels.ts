import type { PipelineStage } from '@/types'

export const STAGE_LABELS: Record<PipelineStage, string> = {
  ready: 'Ready',
  plan_review: 'Plan Review',
  backlog: 'Backlog',
  implementation: 'Implementation',
  self_review: 'Self-Review',
  finalization: 'Finalization',
  done: 'Done',
  cancelled: 'Cancelled',
  on_hold: 'On Hold',
}

// The stages with their own spawner and model, in pipeline order; hand-kept parity
// with Go validStageModelKeys (server/internal/api/tasks/pipeline_config_routes.go).
export const AGENT_STAGES = ['backlog', 'plan_review', 'implementation', 'self_review', 'finalization'] as const
export type AgentStage = typeof AGENT_STAGES[number]
export const AGENT_STAGE_LABELS: Record<AgentStage, string> = {
  backlog: 'Concept',
  plan_review: 'Plan',
  implementation: STAGE_LABELS.implementation,
  self_review: STAGE_LABELS.self_review,
  finalization: STAGE_LABELS.finalization,
}

export const STAGE_DESCRIPTIONS: Record<PipelineStage, string> = {
  ready: 'Task is ready to enter the pipeline',
  plan_review: 'Reviewing the generated execution plan before implementation',
  backlog: 'Exploring ideas and defining the task scope',
  implementation: 'Agent is actively writing code or making changes',
  self_review: 'Agent is reviewing its own output for correctness',
  finalization: 'Wrapping up changes and preparing for completion',
  done: 'Task has been completed successfully',
  cancelled: 'Task was cancelled and will not be processed further',
  on_hold: 'Task is paused awaiting user approval or input',
}

export type BoardColumnId = 'backlog' | 'ready' | 'plan_review' | 'in_progress' | 'done'

export interface BoardColumn {
  id: BoardColumnId
  label: string
  stages: PipelineStage[]
}

// R13: the five pipeline board columns and the stages each one holds.
// Done also holds cancelled rows; on_hold sits in In progress (the server flags it needsUser).
export const BOARD_COLUMNS: BoardColumn[] = [
  { id: 'backlog', label: 'Backlog', stages: ['backlog'] },
  { id: 'ready', label: 'Ready', stages: ['ready'] },
  { id: 'plan_review', label: 'Plan review', stages: ['plan_review'] },
  { id: 'in_progress', label: 'In progress', stages: ['implementation', 'self_review', 'finalization', 'on_hold'] },
  { id: 'done', label: 'Done', stages: ['done', 'cancelled'] },
]

export function boardColumnOf(stage: PipelineStage): BoardColumnId | null {
  return BOARD_COLUMNS.find(c => c.stages.includes(stage))?.id ?? null
}

/** Tasks the board shows outside its Done column (done and cancelled are closed). */
export function openTaskCount(tasks: readonly { currentStage: PipelineStage }[]): number {
  return tasks.filter(t => boardColumnOf(t.currentStage) !== 'done').length
}
