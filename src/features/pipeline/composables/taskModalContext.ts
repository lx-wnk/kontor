import type { InjectionKey, Ref } from 'vue'
import type { UseLineComments } from '@/features/pipeline/composables/useLineComments'
import type { UseTaskActions } from '@/features/pipeline/composables/useTaskActions'
import type { UseTaskChanges } from '@/features/pipeline/composables/useTaskChanges'
import type { UseTaskConcept } from '@/features/pipeline/composables/useTaskConcept'
import type { UseTaskDetails } from '@/features/pipeline/composables/useTaskDetails'
import type { UseTaskPullRequest } from '@/features/pipeline/composables/useTaskPullRequest'
import type { PipelineTask } from '@/types'
import { inject } from 'vue'

export const TaskRefKey: InjectionKey<Ref<PipelineTask | null>> = Symbol('taskRef')
export const TaskDetailsKey: InjectionKey<UseTaskDetails> = Symbol('taskDetails')
export const TaskConceptKey: InjectionKey<UseTaskConcept> = Symbol('taskConcept')
export const TaskActionsKey: InjectionKey<UseTaskActions> = Symbol('taskActions')

/** What the task changed, the change request being written, and its pull request. */
export interface TaskWork { changes: UseTaskChanges, comments: UseLineComments, pullRequest: UseTaskPullRequest }
export const TaskWorkKey: InjectionKey<TaskWork> = Symbol('taskWork')

export function useInjectedTask(): Ref<PipelineTask | null> {
  const task = inject(TaskRefKey)
  if (!task)
    throw new Error('useInjectedTask must be used within a TaskModal')
  return task
}

export function useInjectedTaskDetails(): UseTaskDetails {
  const details = inject(TaskDetailsKey)
  if (!details)
    throw new Error('useInjectedTaskDetails must be used within a TaskModal')
  return details
}

export function useInjectedTaskConcept(): UseTaskConcept {
  const concept = inject(TaskConceptKey)
  if (!concept)
    throw new Error('useInjectedTaskConcept must be used within a TaskModal')
  return concept
}

export function useInjectedTaskActions(): UseTaskActions {
  const actions = inject(TaskActionsKey)
  if (!actions)
    throw new Error('useInjectedTaskActions must be used within a TaskModal')
  return actions
}

export function useInjectedTaskWork(): TaskWork {
  const work = inject(TaskWorkKey)
  if (!work)
    throw new Error('useInjectedTaskWork must be used within a TaskModal')
  return work
}
