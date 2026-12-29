<script setup lang="ts">
import type { Agent, PipelineTask } from '@/types'
import { onClickOutside } from '@vueuse/core'
import { computed, defineAsyncComponent, nextTick, ref, useId, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { mailTitle, usePendingMails } from '@/composables/usePendingMails'
import { actionLabel, renderableActions, runAction } from '@/composables/useRunAction'
import { toast } from '@/composables/useToast'
import { useAgents } from '@/features/agents'
import TaskPendingRequests from '@/features/pipeline/components/task/TaskPendingRequests.vue'
import TaskSlashCommandMenu from '@/features/pipeline/components/TaskSlashCommandMenu.vue'
import { useInjectedTask, useInjectedTaskActions, useInjectedTaskConcept, useInjectedTaskDetails } from '@/features/pipeline/composables/taskModalContext'
import { usePipelineConfig } from '@/features/pipeline/composables/usePipelineConfig'
import { nextStepOf, otherActions } from '@/features/pipeline/nextStep'
import { OPEN_LABELS, sessionOf } from '@/utils/openTarget'

const emit = defineEmits<{ openChat: [task: PipelineTask], openSession: [agent: Agent], openPlan: [taskId: string] }>()

const MailApproval = defineAsyncComponent(() => import('@/components/MailApproval.vue'))

const task = useInjectedTask()
const { isActing, actionError, actionSuccess, handleAction, pendingRequests, latestRunError } = useInjectedTaskDetails()
const { additionalPrompt, analysisInfo, cancelConfirm, completeConfirm, slashCommands, onCancelClick, onCompleteClick, onAnalyze, onSlashSelect } = useInjectedTaskActions()
const { readyToApprove } = useInjectedTaskConcept()
const { isRetryQueued } = usePipelineConfig()

watch(actionError, (msg) => {
  if (msg)
    toast.error(msg)
})

const { agents } = useAgents({ autoStart: false })
const session = computed(() => task.value ? sessionOf(task.value, agents.value) : undefined)
const { mails: allMails, state: mailsState } = usePendingMails()
const mails = computed(() => allMails.value.filter(m => m.taskId === task.value?.id))
const openMails = ref<Record<string, boolean>>({})
const step = computed(() => task.value && nextStepOf(task.value, {
  pending: pendingRequests.value.length,
  mails: mails.value.length,
  mailsKnown: mailsState.value === 'ready',
  hasSession: !!session.value,
  readyToApprove: readyToApprove.value,
  runError: latestRunError.value,
  retryQueued: isRetryQueued(task.value.latestStageRunStatus),
}))
const others = computed(() => task.value && step.value ? renderableActions(otherActions(task.value, step.value)) : [])
const DOT = { waiting: 'k-dot--waiting', failed: 'k-dot--error', running: 'k-dot--working', idle: '' }
const needsUser = computed(() => step.value?.tone === 'waiting' || step.value?.tone === 'failed')

// Both start the agent again, and both can take a word on what to do differently.
const takesInstruction = computed(() => step.value?.buttons.some(b => b === 'retry' || b === 'resume') ?? false)
const slashMenuRef = ref<InstanceType<typeof TaskSlashCommandMenu> | null>(null)
const uid = useId()

function label(button: string): string {
  return (OPEN_LABELS as Record<string, string>)[button] ?? actionLabel(button)
}

function run(button: string): void {
  if (!task.value)
    return
  if (button === 'chat')
    return emit('openChat', task.value)
  if (button === 'plan')
    return emit('openPlan', task.value.id)
  if (button === 'session')
    return session.value ? emit('openSession', session.value) : undefined
  if (button === 'cancel')
    return onCancelClick()
  if (button === 'complete')
    return onCompleteClick()
  const { id } = task.value
  const instruction = additionalPrompt.value.trim()
  void handleAction(() => runAction(id, button, takesInstruction.value && instruction ? { additionalPrompt: instruction } : undefined))
}

const menu = ref<HTMLElement | null>(null)
const menuButton = ref<InstanceType<typeof AppButton> | null>(null)
const menuOpen = ref(false)
onClickOutside(menu, () => {
  menuOpen.value = false
})
watch(() => task.value?.id, () => {
  menuOpen.value = false
})
async function closeMenu(): Promise<void> {
  menuOpen.value = false
  await nextTick()
  ;(menuButton.value?.$el as HTMLElement | undefined)?.focus()
}
// Cancel and Mark Done ask for a second click, so the menu stays open for it.
function runFromMenu(action: string): void {
  if (action !== 'cancel' && action !== 'complete')
    menuOpen.value = false
  run(action)
}
const showsSession = computed(() => !!session.value && !step.value?.buttons.includes('session'))
const canAnalyze = computed(() => task.value?.latestStageRunStatus === 'failed')

const CONFIRM: Record<string, string> = {
  cancel: 'This stops the running agent and marks the task cancelled. A worktree with uncommitted or unpushed work stays on disk, but its work can then only be discarded. Mark Done stops the agent too and keeps Merge and Open pull request.',
  complete: 'This stops the running agent and marks the task done. A worktree with uncommitted or unpushed work stays on disk.',
}
const asking = computed(() => cancelConfirm.value ? 'cancel' : completeConfirm.value ? 'complete' : null)
</script>

<template>
  <footer v-if="task && step" class="shrink-0 border-t border-line px-5 py-4" data-testid="task-next-step">
    <div class="flex flex-wrap items-center gap-x-4 gap-y-3">
      <div class="flex min-w-[14rem] flex-1 items-start gap-2.5" role="status">
        <span class="k-dot mt-1.5" :class="DOT[step.tone]" aria-hidden="true" />
        <div class="min-w-0">
          <p class="body-strong text-fg" data-testid="task-step-headline">
            {{ step.headline }}
          </p>
          <p v-if="step.detail" class="line-clamp-3 break-words text-xs" :class="step.tone === 'failed' ? 'text-danger-text' : 'text-fg-mute'" :title="step.detail">
            {{ step.detail }}
          </p>
          <p v-if="actionSuccess" class="text-xs text-info-text">
            {{ actionSuccess }}
          </p>
          <p v-if="analysisInfo" class="text-xs text-success-text">
            Analysis agent started (PID {{ analysisInfo.pid }}). It is in the agents list.
          </p>
        </div>
      </div>

      <div v-if="pendingRequests.length" class="max-h-[35dvh] w-full overflow-y-auto rounded-md border border-warning-line bg-warning-soft px-3.5 py-3">
        <TaskPendingRequests />
      </div>

      <div v-if="mails.length" class="flex max-h-[42dvh] w-full flex-col gap-3 overflow-y-auto">
        <details v-for="mail in mails" :key="mail.id" data-testid="task-mail" @toggle="openMails[mail.id] = ($event.target as HTMLDetailsElement).open">
          <summary class="cursor-pointer text-[0.8125rem] text-fg [overflow-wrap:anywhere]">
            {{ mailTitle(mail) }}
          </summary>
          <MailApproval v-if="openMails[mail.id]" class="mt-2" :mail="mail" />
        </details>
      </div>

      <div v-if="takesInstruction" class="relative w-full">
        <TaskSlashCommandMenu ref="slashMenuRef" v-model="additionalPrompt" :commands="slashCommands" @select="onSlashSelect" />
        <label :for="`${uid}-instruction`" class="sr-only">Instruction for the agent, optional</label>
        <textarea
          :id="`${uid}-instruction`"
          v-model="additionalPrompt"
          rows="2"
          class="w-full resize-none rounded border border-line bg-raised px-2.5 py-1.5 text-xs text-fg placeholder:text-fg-mute focus-visible:border-accent focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent"
          placeholder="Tell the agent what to do differently (optional)"
          @keydown="slashMenuRef?.onKeydown($event)"
        />
      </div>

      <div class="ml-auto flex items-center gap-2">
        <div v-if="others.length || showsSession || canAnalyze" ref="menu" class="relative" @keydown.esc="menuOpen && ($event.stopPropagation(), closeMenu())">
          <AppButton ref="menuButton" variant="ghost" :aria-expanded="menuOpen" :aria-controls="`${uid}-more`" data-testid="task-more" @click="menuOpen = !menuOpen">
            More
          </AppButton>
          <div v-if="menuOpen" :id="`${uid}-more`" class="absolute bottom-full right-0 z-20 mb-2 flex max-h-[60dvh] w-64 flex-col overflow-y-auto gap-1 rounded-md border border-line-strong bg-card p-1.5 shadow-lg" data-testid="task-more-menu">
            <button v-if="showsSession" type="button" class="more shrink-0" @click="runFromMenu('session')">
              {{ OPEN_LABELS.session }}
            </button>
            <button v-if="canAnalyze" type="button" class="more shrink-0" :disabled="isActing" title="Starts a separate Claude session that gets the failure as context" @click="menuOpen = false; onAnalyze()">
              Analyze the failure
            </button>
            <button
              v-for="a in others"
              :key="a.action"
              type="button"
              class="more shrink-0"
              :class="a.action === 'cancel' && 'text-danger-text'"
              :disabled="isActing"
              @click="runFromMenu(a.action)"
            >
              {{ asking === a.action ? `Confirm: ${actionLabel(a.action)}` : actionLabel(a.action) }}
            </button>
            <p v-if="asking" class="px-2.5 pb-1.5 text-xs text-fg-mute" role="status">
              {{ CONFIRM[asking] }}
            </p>
          </div>
        </div>
        <AppButton
          v-for="(button, i) in [...step.buttons].reverse()"
          :key="button"
          :variant="i === step.buttons.length - 1 && needsUser ? 'primary' : 'secondary'"
          :disabled="isActing"
          :data-testid="i === step.buttons.length - 1 ? 'task-step-primary' : 'task-step-secondary'"
          @click="run(button)"
        >
          {{ label(button) }}
        </AppButton>
      </div>
    </div>
  </footer>
</template>

<style scoped>
.more { width: 100%; padding: 6px 10px; border: 0; border-radius: var(--radius-sm); background: transparent; font: inherit; font-size: 0.8125rem; text-align: left; cursor: pointer; }
.more:hover:enabled { background: var(--surface-2); }
.more:disabled { opacity: 0.5; cursor: default; }
</style>
