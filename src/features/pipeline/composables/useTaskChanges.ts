import type { Ref } from 'vue'
import type { ChangedFile, TaskChanges, TaskFilePatch, TaskWorkAction } from '@/features/pipeline/taskWork'
import type { PipelineTask } from '@/types'
import { parsePatch } from 'diff'
import { ref, shallowRef, watch } from 'vue'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'

export interface DiffLine {
  kind: 'add' | 'del' | 'context' | 'meta'
  text: string
  old: number | null
  new: number | null
}

/** The lines of a patch with their numbers. A `meta` line is a hunk header or git's note on a missing newline. */
export function parseDiffLines(patch: string): DiffLine[] {
  return parsePatch(patch).flatMap(file => file.hunks.flatMap((hunk) => {
    let oldNo = hunk.oldStart
    let newNo = hunk.newStart
    // parsePatch moves the start of an empty side by one.
    const range = (start: number, lines: number) => `${lines ? start : start - 1},${lines}`
    const header: DiffLine = { kind: 'meta', text: `@@ -${range(oldNo, hunk.oldLines)} +${range(newNo, hunk.newLines)} @@`, old: null, new: null }
    return [header, ...hunk.lines.map((line): DiffLine => {
      const text = line.slice(1)
      switch (line[0]) {
        case '+': return { kind: 'add', text, old: null, new: newNo++ }
        case '-': return { kind: 'del', text, old: oldNo++, new: null }
        case '\\': return { kind: 'meta', text: text.trim(), old: null, new: null }
        default: return { kind: 'context', text, old: oldNo++, new: newNo++ }
      }
    })]
  }))
}

/** "2 commits", or null when the server could not tell where the branch started. The server lists at most 100. */
export function commitCount({ base, commits: { length } }: TaskChanges): string | null {
  if (base === null)
    return null
  return length === 100 ? '100 or more commits' : `${length} commit${length === 1 ? '' : 's'}`
}

export async function fetchFilePatch(
  taskId: string,
  changes: TaskChanges,
  file: ChangedFile,
): Promise<TaskFilePatch> {
  const query = new URLSearchParams({ path: file.path, base: changes.base ?? changes.head, rev: changes.revision })
  if (file.oldPath)
    query.set('oldPath', file.oldPath)
  const res = await fetchWithRateLimitRetry(`/api/tasks/${taskId}/changes/file?${query}`)
  if (!res.ok)
    throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
  return await res.json() as TaskFilePatch
}

/** The action under way per task ID. Kept here because a push outlives the dialog it was started in. */
export const runningActions = ref(new Map<string, TaskWorkAction>())

/** What a task changed and what can be done with it. Read while `needed`, and again whenever the task moves on. */
export function useTaskChanges(task: Ref<PipelineTask | null>, needed: () => boolean) {
  const changes = shallowRef<TaskChanges | null>(null)
  const loading = ref(false)
  const error = ref('')
  /** The head the user last looked at; a merge or push of another one has to be announced first. */
  const seenHead = ref<string | null>(null)
  let latest = 0

  function markSeen(): void {
    seenHead.value = changes.value?.head ?? null
  }

  /** Reads the state without the user having asked for it. */
  async function load(): Promise<void> {
    const id = task.value?.id
    if (!id)
      return
    const call = ++latest
    loading.value = true
    error.value = ''
    try {
      const res = await fetchWithRateLimitRetry(`/api/tasks/${id}/changes`)
      if (!res.ok)
        throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
      const body = await res.json() as TaskChanges
      if (call !== latest)
        return
      const isFirst = !changes.value
      changes.value = body
      if (isFirst)
        markSeen()
    }
    catch (e) {
      if (call === latest)
        error.value = errorMessage(e)
    }
    finally {
      if (call === latest)
        loading.value = false
    }
  }

  /** Reads the state for a user who is looking at it. */
  async function refresh(): Promise<void> {
    await load()
    markSeen()
  }

  // One getter each: a single one returning an array would fire on every task event.
  watch(
    [() => task.value?.id, needed, () => task.value?.currentStage, () => task.value?.latestStageRunStatus, () => task.value?.outcome],
    ([id, isNeeded], prev) => {
      if (id !== prev?.[0]) {
        latest++
        changes.value = null
        loading.value = false
        error.value = ''
      }
      if (isNeeded)
        void load()
    },
    { immediate: true },
  )

  return { changes, loading, error, seenHead, load, refresh, markSeen }
}

export type UseTaskChanges = ReturnType<typeof useTaskChanges>
