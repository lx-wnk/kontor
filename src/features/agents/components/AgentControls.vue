<script setup lang="ts">
import type { Agent } from '@/types'
import { computed, ref, useId } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { runAction } from '@/composables/useRunAction'
import { toast } from '@/composables/useToast'
import { ManagedByKontor, ManagedByPipeline } from '@/sdk.generated'
import { errorMessage } from '@/utils/errorMessage'
import { friendlyProjectName } from '@/utils/friendlyProjectName'

const props = defineProps<{ agent: Agent }>()

const name = computed(() => props.agent.sessionTitle || friendlyProjectName(props.agent.projectName))
const local = computed(() => {
  const a = props.agent
  return a.provider === 'claude' && !a.machine && !a.internalProcess && a.status !== 'finished'
})
const byPipeline = computed(() => props.agent.managedBy === ManagedByPipeline && Boolean(props.agent.pipelineTaskId))
// Escape ends a turn; without one there is nothing to interrupt.
const inTurn = computed(() => local.value && !byPipeline.value && props.agent.working)
// The Kontor session has its own End button.
const canStop = computed(() => local.value && !byPipeline.value && props.agent.managedBy !== ManagedByKontor)

const open = ref(false)
const busy = ref(false)
const error = ref('')
// Set by the server for a pipeline agent the list could not tell apart from a plain session.
const refusedForTask = ref('')
const taskId = computed(() => byPipeline.value ? props.agent.pipelineTaskId! : refusedForTask.value)
const titleId = useId()
const stopButton = ref<HTMLElement | null>(null)

function ask() {
  error.value = ''
  refusedForTask.value = ''
  open.value = true
}

async function post(action: 'interrupt' | 'stop'): Promise<void> {
  const { pid, sessionId } = props.agent
  const res = await fetch(`/api/agents/${pid}/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ sessionId }),
  })
  if (res.ok)
    return
  const body = await res.json().catch(() => ({})) as { error?: string, taskId?: string }
  refusedForTask.value = body.taskId ?? ''
  throw new Error(body.error || `HTTP ${res.status}`)
}

async function interrupt() {
  busy.value = true
  try {
    await post('interrupt')
    toast.success(`Interrupted ${name.value}.`)
    // The button goes away with the turn; keep the keyboard user here.
    stopButton.value?.focus()
  }
  catch (e) {
    toast.error(errorMessage(e))
  }
  finally {
    busy.value = false
  }
}

async function confirm() {
  busy.value = true
  error.value = ''
  const label = name.value
  try {
    if (taskId.value) {
      await runAction(taskId.value, 'cancel')
      toast.success('Task cancelled.')
    }
    else {
      await post('stop')
      toast.success(`Stopped ${label}.`)
    }
    open.value = false
  }
  catch (e) {
    error.value = errorMessage(e)
    if (!open.value)
      toast.error(error.value)
  }
  finally {
    busy.value = false
  }
}
</script>

<template>
  <button
    v-if="inTurn && agent.liveInjectable"
    type="button"
    class="k-btn k-btn--secondary"
    title="Ends the current turn, like Esc in the session's terminal. The session stays."
    :aria-label="`Interrupt ${name}`"
    :disabled="busy"
    data-testid="agent-interrupt"
    @click="interrupt"
  >
    <AppIcon name="pause" /><span class="agent-control-label">Interrupt</span>
  </button>
  <button
    v-if="canStop || byPipeline"
    ref="stopButton"
    type="button"
    class="k-btn k-btn--secondary text-danger-text"
    :title="byPipeline ? 'Cancel task' : 'Stop'"
    :aria-label="byPipeline ? `Cancel task ${agent.pipelineTaskTitle ?? ''}`.trim() : `Stop ${name}`"
    data-testid="agent-stop"
    @click="ask"
  >
    <AppIcon name="stop" /><span class="agent-control-label">{{ byPipeline ? 'Cancel task' : 'Stop' }}</span>
  </button>
  <span v-if="inTurn && !agent.liveInjectable" class="small text-fg-mute self-center" data-testid="agent-interrupt-why">To interrupt, press Esc in its terminal.</span>

  <AppModal :open="open" :z-index="1100" width="480px" :labelled-by="titleId" @close="open = false">
    <div class="k-dialog__head">
      <h2 :id="titleId" class="k-dialog__title">
        {{ taskId ? 'Cancel the task?' : 'Stop this session?' }}
      </h2>
    </div>
    <div class="k-dialog__body" data-testid="agent-stop-dialog">
      <p v-if="taskId" class="body text-fg-soft break-words">
        This session works on the pipeline task <strong class="text-fg">{{ agent.pipelineTaskTitle || taskId }}</strong>. Cancelling stops the agent and marks the task cancelled. A worktree with uncommitted or unpushed work stays on disk.
      </p>
      <p v-else class="body text-fg-soft break-words">
        Ends <strong class="text-fg">{{ name }}</strong> in <span class="mono-small">{{ agent.cwd }}</span>. The conversation is kept: resume it from History.
      </p>
      <p v-if="error" role="alert" class="body text-danger-text" data-testid="agent-stop-error">
        {{ error }}
      </p>
    </div>
    <div class="k-dialog__foot">
      <button type="button" class="k-btn k-btn--secondary" data-autofocus data-testid="agent-stop-keep" @click="open = false">
        Keep running
      </button>
      <button type="button" class="k-btn k-btn--danger" :disabled="busy" data-testid="agent-stop-confirm" @click="confirm">
        <template v-if="taskId">
          {{ busy ? 'Cancelling…' : 'Cancel task' }}
        </template>
        <template v-else>
          {{ busy ? 'Stopping…' : 'Stop session' }}
        </template>
      </button>
    </div>
  </AppModal>
</template>
