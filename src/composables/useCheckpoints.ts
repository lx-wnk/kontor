import type { Ref } from 'vue'
import { onUnmounted, ref, watch } from 'vue'
import { errorMessage } from '../utils/errorMessage'
import { subscribeSse } from './sseConnection'
import { toast } from './useToast'

export interface Checkpoint {
  id: string
  taskId: string
  seq: number
  commitSha: string
  filesChanged: number
  preRevert: boolean
  createdAt: string
}

export function useCheckpoints(taskId: Ref<string | null>) {
  const checkpoints = ref<Checkpoint[]>([])
  const loading = ref(false)
  const reverting = ref(false)
  const error = ref<string | null>(null)

  async function load(id: string) {
    loading.value = true
    error.value = null
    try {
      const res = await fetch(`/api/tasks/${id}/checkpoints`)
      if (!res.ok)
        throw new Error(`HTTP ${res.status}`)
      checkpoints.value = await res.json() as Checkpoint[]
    }
    catch (err) {
      error.value = errorMessage(err)
      toast.error(`Failed to load checkpoints: ${error.value}`)
    }
    finally {
      loading.value = false
    }
  }

  function handleCheckpointAdded(cp: Checkpoint) {
    if (cp.taskId !== taskId.value)
      return
    if (checkpoints.value.some(c => c.id === cp.id))
      return
    checkpoints.value = [cp, ...checkpoints.value]
  }

  onUnmounted(subscribeSse({
    topic: 'tasks',
    onMessage(data) {
      try {
        const event = JSON.parse(data) as { type: string, payload?: unknown }
        if (event.type === 'checkpoint_added')
          handleCheckpointAdded(event.payload as Checkpoint)
      }
      catch {
        // ignore malformed messages
      }
    },
    onUp(missed) {
      if (missed && taskId.value)
        void load(taskId.value)
    },
  }))

  watch(taskId, (id) => {
    checkpoints.value = []
    if (id)
      void load(id)
  }, { immediate: true })

  async function revert(cpId: string): Promise<void> {
    const id = taskId.value
    if (!id || reverting.value)
      return
    error.value = null
    reverting.value = true
    try {
      const res = await fetch(`/api/tasks/${id}/checkpoints/${cpId}/revert`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'Origin': window.location.origin },
      })
      if (!res.ok) {
        const body = await res.json().catch(() => ({ error: `HTTP ${res.status}` }))
        throw new Error(body.error || 'Revert failed')
      }
      // Reload so the auto-captured pre-revert checkpoint appears.
      await load(id)
    }
    catch (err) {
      error.value = errorMessage(err)
      toast.error(`Revert failed: ${error.value}`)
    }
    finally {
      reverting.value = false
    }
  }

  return { checkpoints, loading, reverting, error, revert }
}
