import type { Ref } from 'vue'
import type { TaskPullRequest } from '@/features/pipeline/taskWork'
import type { PipelineTask } from '@/types'
import { ref, shallowRef, watch } from 'vue'
import { useVisibilityPolling } from '@/composables/useVisibilityPolling'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'

const POLL_MS = 30_000
/** How long GitHub is given to start the checks of a push. */
const CHECKS_START_MS = 3 * 60_000

/** State and checks of a finished task's pull request, read again only while checks are running or about to start. */
export function useTaskPullRequest(task: Ref<PipelineTask | null>) {
  const pullRequest = shallowRef<TaskPullRequest | null>(null)
  const error = ref('')
  let latest = 0
  let pushed: { head: string, until: number } | null = null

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

  /** After a push GitHub first has no checks, or still answers for the commit before. */
  async function awaitChecks(taskId: string, head: string): Promise<void> {
    if (task.value?.id !== taskId)
      return
    pushed = { head, until: Date.now() + CHECKS_START_MS }
    await load()
  }

  function checksMayChange(): boolean {
    const pr = pullRequest.value
    const approval = task.value?.mergeApproval
    if (pr?.checks.state === 'pending' || (approval && !approval.stopped))
      return true
    return !!pushed && Date.now() <= pushed.until && (!pr || pr.headSha !== pushed.head || pr.checks.state === 'none')
  }

  watch([() => task.value?.id, () => task.value?.currentStage, () => task.value?.draftPrUrl], ([id], prev) => {
    if (id !== prev?.[0])
      pushed = null
    latest++
    pullRequest.value = null
    error.value = ''
    void load()
  }, { immediate: true })

  // Kontor merged it, or stopped.
  watch(() => JSON.stringify(task.value?.mergeApproval ?? null), () => void load())

  useVisibilityPolling(() => {
    if (checksMayChange())
      return load()
  }, POLL_MS)

  return { pullRequest, error, load, awaitChecks }
}

export type UseTaskPullRequest = ReturnType<typeof useTaskPullRequest>
