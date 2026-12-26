import type { Ref } from 'vue'
import type { TaskPullRequest } from '@/features/pipeline/taskWork'
import type { PipelineTask } from '@/types'
import { ref, shallowRef, watch } from 'vue'
import { useVisibilityPolling } from '@/composables/useVisibilityPolling'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'

const POLL_MS = 30_000

/** State and checks of a finished task's pull request, read again only while checks are running. */
export function useTaskPullRequest(task: Ref<PipelineTask | null>) {
  const pullRequest = shallowRef<TaskPullRequest | null>(null)
  const error = ref('')
  let latest = 0

  async function load(): Promise<void> {
    if (task.value?.currentStage !== 'done' || !task.value.draftPrUrl)
      return
    const call = ++latest
    try {
      const res = await fetchWithRateLimitRetry(`/api/tasks/${task.value.id}/pull-request`)
      if (!res.ok)
        throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
      const body = await res.json() as TaskPullRequest
      if (call === latest) {
        pullRequest.value = body
        error.value = ''
      }
    }
    catch (e) {
      if (call === latest)
        error.value = errorMessage(e)
    }
  }

  watch(() => [task.value?.id, task.value?.currentStage, task.value?.draftPrUrl], () => {
    latest++
    pullRequest.value = null
    error.value = ''
    void load()
  }, { immediate: true })

  useVisibilityPolling(() => {
    if (pullRequest.value?.checks.state === 'pending')
      return load()
  }, POLL_MS)

  return { pullRequest, error, load }
}

export type UseTaskPullRequest = ReturnType<typeof useTaskPullRequest>
