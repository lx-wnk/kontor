import type { Ref } from 'vue'
import type { PipelineTask } from '@/types'
import { computed, ref, watch } from 'vue'
import { completedPhasesFromTurns, fetchRefineTurns, lastAssistantContent } from '@/features/pipeline/composables/useRefinementChat'

/** Spec and plan of a task, and how far its refinement got. */
export function useTaskConcept(task: Ref<PipelineTask | null>) {
  const spec = ref<string | null>(null)
  const plan = ref<string | null>(null)
  const lastReply = ref('')
  const phases = ref<string[]>([])

  // The task list strips metadata (it can run into tens of KB per task), so the one task is fetched for it.
  async function loadConcept(id: string): Promise<void> {
    const full = await fetch(`/api/tasks/${id}`)
      .then(res => res.ok ? res.json() as Promise<PipelineTask> : null)
      .catch(() => null)
    if (task.value?.id !== id)
      return
    spec.value = typeof full?.metadata?.spec === 'string' ? full.metadata.spec : null
    plan.value = typeof full?.metadata?.plan === 'string' ? full.metadata.plan : null
  }

  async function loadRefinement(id: string): Promise<void> {
    const turns = await fetchRefineTurns(id).catch(() => null)
    if (!turns || task.value?.id !== id)
      return
    lastReply.value = lastAssistantContent(turns)
    phases.value = completedPhasesFromTurns(turns)
  }

  watch(
    () => [task.value?.id, task.value?.currentStage, task.value?.refineStatus] as const,
    ([id, stage], prev) => {
      if (id !== prev?.[0]) {
        spec.value = plan.value = null
        lastReply.value = ''
        phases.value = []
      }
      if (!id)
        return
      void loadConcept(id)
      if (stage === 'backlog')
        void loadRefinement(id)
    },
    { immediate: true },
  )

  // draft_ready alone only says that the assistant answered.
  const readyToApprove = computed(() =>
    task.value?.currentStage === 'backlog'
    && task.value.refineStatus === 'draft_ready'
    && (!!spec.value || !!plan.value || phases.value.includes('approval')),
  )

  return { spec, plan, lastReply, phases, readyToApprove }
}

export type UseTaskConcept = ReturnType<typeof useTaskConcept>
