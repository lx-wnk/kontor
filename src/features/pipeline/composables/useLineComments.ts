import type { Ref } from 'vue'
import type { LineComment } from '@/features/pipeline/taskWork'
import type { PipelineTask } from '@/types'
import { useEventListener } from '@vueuse/core'
import { computed, ref, watch } from 'vue'
import { toast } from '@/composables/useToast'

/**
 * A comment not sent yet, with the revision of the diff it was written on. While its field is open, `draft` holds
 * what is typed there and `text` what Cancel returns to, empty for a new comment.
 */
export interface DraftComment extends LineComment { id: string, revision: string, draft?: string }

export interface Drafts { message: string, comments: DraftComment[] }

/** What would be sent for a comment; an open field left empty does not count. */
export const textOf = (c: DraftComment) => c.draft?.trim() || c.text

const storageKey = (taskId: string) => `task-comments:${taskId}`

function read(taskId: string | undefined): Drafts {
  try {
    const stored = JSON.parse(localStorage.getItem(storageKey(taskId ?? '')) ?? '{}') as Partial<Drafts>
    return { message: stored.message ?? '', comments: Array.isArray(stored.comments) ? stored.comments : [] }
  }
  catch {
    return { message: '', comments: [] }
  }
}

/** The change request being written for a task. It stays in this browser until the server has taken it. */
export function useLineComments(task: Ref<PipelineTask | null>) {
  const drafts = ref<Drafts>({ message: '', comments: [] })
  const currentId = () => task.value?.id

  watch(currentId, id => drafts.value = read(id), { immediate: true })
  // Another tab of this browser may write for the same task.
  useEventListener(window, 'storage', (e) => {
    const id = currentId()
    if (!id || e.key !== storageKey(id))
      return
    const stored = read(id)
    // A field opened here and still empty is in no storage.
    const empty = drafts.value.comments.filter(c => !textOf(c) && !stored.comments.some(s => s.id === c.id))
    drafts.value = { ...stored, comments: [...stored.comments, ...empty] }
  })

  // Takes the task's id because a request or an open field can outlive the modal.
  function update(taskId: string, change: (d: Drafts) => Drafts): void {
    const next = change(taskId === currentId() ? drafts.value : read(taskId))
    if (taskId === currentId())
      drafts.value = next
    const comments = next.comments.filter(textOf)
    try {
      if (next.message || comments.length)
        localStorage.setItem(storageKey(taskId), JSON.stringify({ ...next, comments }))
      else
        localStorage.removeItem(storageKey(taskId))
    }
    catch {
      toast.error('This browser could not store your comments. They are lost when the page closes.')
    }
  }

  return {
    drafts,
    count: computed(() => drafts.value.comments.filter(textOf).length),
    setMessage: (taskId: string, message: string) => update(taskId, d => ({ ...d, message })),
    put: (taskId: string, comment: DraftComment) => update(taskId, d => ({
      ...d,
      comments: d.comments.some(c => c.id === comment.id)
        ? d.comments.map(c => c.id === comment.id ? comment : c)
        : [...d.comments, comment],
    })),
    remove: (taskId: string, id: string) => update(taskId, d => ({ ...d, comments: d.comments.filter(c => c.id !== id) })),
    /** Drops what was sent; what was written or edited meanwhile stays. */
    dropSent: (taskId: string, sent: Drafts) => update(taskId, d => ({
      message: d.message === sent.message ? '' : d.message,
      comments: d.comments.filter(c => !sent.comments.some(s => s.id === c.id && textOf(s) === textOf(c))),
    })),
  }
}

export type UseLineComments = ReturnType<typeof useLineComments>
