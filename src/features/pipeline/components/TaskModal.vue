<script setup lang="ts">
import type { Agent, PipelineTask } from '@/types'
import { useIntervalFn } from '@vueuse/core'
import { computed, nextTick, provide, ref, watch } from 'vue'
import AppChip from '@/components/ui/AppChip.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { shortId, useCopyId } from '@/composables/useCopyId'
import { useRovingTabList } from '@/composables/useRovingTabList'
import TaskActivityTab from '@/features/pipeline/components/task/TaskActivityTab.vue'
import TaskChangesTab from '@/features/pipeline/components/task/TaskChangesTab.vue'
import TaskDetailsTab from '@/features/pipeline/components/task/TaskDetailsTab.vue'
import TaskNextStep from '@/features/pipeline/components/task/TaskNextStep.vue'
import TaskOutcomeBar from '@/features/pipeline/components/task/TaskOutcomeBar.vue'
import TaskOverviewTab from '@/features/pipeline/components/task/TaskOverviewTab.vue'
import { TaskActionsKey, TaskConceptKey, TaskDetailsKey, TaskRefKey, TaskWorkKey } from '@/features/pipeline/composables/taskModalContext'
import { useLineComments } from '@/features/pipeline/composables/useLineComments'
import { usePipelineConfig } from '@/features/pipeline/composables/usePipelineConfig'
import { useTaskActions } from '@/features/pipeline/composables/useTaskActions'
import { useTaskChanges } from '@/features/pipeline/composables/useTaskChanges'
import { useTaskConcept } from '@/features/pipeline/composables/useTaskConcept'
import { useTaskDetails } from '@/features/pipeline/composables/useTaskDetails'
import { useTaskPullRequest } from '@/features/pipeline/composables/useTaskPullRequest'
import { PluginSlot } from '@/features/plugins'
import { secondsUntil } from '@/utils/retryCountdown'
import { STAGE_LABELS } from '@/utils/stageLabels'
import { stageTone } from '@/utils/statusColors'

const props = defineProps<{ task: PipelineTask | null }>()
const emit = defineEmits<{ close: [], navigate: [agent: Agent], navigateTask: [taskId: string], openChat: [task: PipelineTask] }>()

const task = computed(() => props.task)
const details = useTaskDetails(task)
const actions = useTaskActions(task, details)
provide(TaskRefKey, task)
provide(TaskDetailsKey, details)
provide(TaskActionsKey, actions)
provide(TaskConceptKey, useTaskConcept(task))

const { isFailedRun, isTerminal } = details

const { copy: copyTaskId, copied: modalCopiedId } = useCopyId(() => props.task?.id ?? '')

const { retryChip, isRetryQueued } = usePipelineConfig()
const modalRetrySecondsLeft = ref(0)
useIntervalFn(() => {
  modalRetrySecondsLeft.value = secondsUntil(props.task?.nextRetryAt)
}, 1000, { immediate: true })
const modalRetryChipInfo = computed(() => task.value?.autoRetryCount == null
  ? null
  : retryChip(task.value.latestStageRunStatus, task.value.autoRetryCount, modalRetrySecondsLeft.value))

const TAB_LABELS = { overview: 'Overview', changes: 'Changes', activity: 'Activity', details: 'Details' }
type Tab = keyof typeof TAB_LABELS
const TABS = Object.keys(TAB_LABELS) as Tab[]

const isJob = computed(() => task.value?.kind === 'job')
// A job works directly in its folder, so its changes can't be told from the user's.
const tabs = computed(() => TABS.filter(key => key !== 'changes' || !isJob.value))

const { activeTab, tabAttrs, panelAttrs, onKeydown, select } = useRovingTabList(tabs, { idPrefix: 'task-modal', initial: 'overview' })

const comments = useLineComments(task)
const showsOutcome = computed(() => isTerminal.value && !isJob.value)
const hasRequest = ref(false)
// Once begun it stays on offer, so that emptying the message does not take the field away.
watch([() => props.task?.id, () => comments.count.value > 0 || comments.drafts.value.message !== ''], ([id, begun], prev) => {
  hasRequest.value = begun || (hasRequest.value && id === prev[0])
}, { immediate: true, flush: 'post' }) // after the drafts of a newly opened task were read
// Stopped in a stage that writes or checks code: a change request can go out next to the usual actions.
const canRequestChanges = computed(() =>
  !isJob.value
  && hasRequest.value
  && ['implementation', 'self_review', 'finalization'].includes(task.value?.currentStage ?? '')
  && (['failed', 'awaiting_user'].includes(task.value?.latestStageRunStatus ?? '') || isRetryQueued(task.value?.latestStageRunStatus)),
)
const changes = useTaskChanges(task, () => activeTab.value === 'changes' || showsOutcome.value || canRequestChanges.value)
const pullRequest = useTaskPullRequest(task)
provide(TaskWorkKey, { changes, comments, pullRequest })

const PR_STATE = {
  draft: { label: 'Draft', tone: 'neutral' },
  open: { label: 'Open', tone: 'success' },
  merged: { label: 'Merged', tone: 'info' },
  closed: { label: 'Closed', tone: 'neutral' },
} as const
const prState = computed(() => pullRequest.pullRequest.value ? PR_STATE[pullRequest.pullRequest.value.state] : null)
const checksChip = computed(() => {
  const checks = pullRequest.pullRequest.value?.checks
  switch (checks?.state) {
    case 'success': return { label: 'Checks passed', tone: 'success' } as const
    case 'failure': return { label: `${checks.failed.length} of ${checks.total} checks failed`, tone: 'danger' } as const
    case 'pending': return { label: 'Checks running', tone: 'info' } as const
    default: return null
  }
})

// The form that had the focus is gone once its request is on the way.
async function onChangesRequested(): Promise<void> {
  select('overview')
  await nextTick()
  document.getElementById(tabAttrs('overview').id)?.focus()
}

function tabLabel(key: Tab): string {
  return key === 'changes' && comments.count.value ? `Changes (${comments.count.value})` : TAB_LABELS[key]
}

// Reset to the first tab whenever a different task is opened.
watch(() => props.task?.id, (id, prevId) => {
  if (id && id !== prevId)
    select('overview')
})
</script>

<template>
  <AppModal :open="!!task" :z-index="1000" :labelled-by="task ? `task-modal-title-${task.id}` : undefined" @close="emit('close')">
    <template v-if="task">
      <header class="flex items-start justify-between gap-3 border-b border-line px-5 py-4">
        <div class="flex min-w-0 flex-col gap-2">
          <h2 :id="`task-modal-title-${task.id}`" class="break-words text-lg font-semibold text-fg">
            {{ task.title }}
          </h2>
          <div class="flex flex-wrap items-center gap-2">
            <AppChip :tone="stageTone(task.currentStage ?? '')" mono uppercase>
              {{ task.currentStage ? (STAGE_LABELS[task.currentStage] ?? task.currentStage) : '' }}
            </AppChip>
            <AppChip v-if="isFailedRun" tone="danger" mono uppercase :bordered="false" title="Latest stage run failed">
              RUN FAILED
            </AppChip>
            <AppChip
              v-if="modalRetryChipInfo"
              tone="info"
              mono
              uppercase
              :bordered="false"
              :title="modalRetryChipInfo.title"
            >
              {{ modalRetryChipInfo.label }}
            </AppChip>
            <AppChip v-if="task.outcome" :tone="task.outcome === 'merged' ? 'success' : 'neutral'" data-testid="task-outcome-chip">
              {{ task.outcome === 'merged' ? 'Merged' : 'Discarded' }}
            </AppChip>
            <a v-if="task.draftPrUrl" :href="task.draftPrUrl" target="_blank" rel="noopener" class="inline-flex" data-testid="task-pr-link">
              <AppChip :tone="prState?.tone ?? 'neutral'">
                PR #{{ task.draftPrNumber }}<template v-if="prState"> · {{ prState.label }}</template>
              </AppChip>
            </a>
            <AppChip v-if="checksChip" :tone="checksChip.tone" data-testid="task-checks-chip">
              {{ checksChip.label }}
            </AppChip>
            <button
              type="button"
              class="rounded border-none bg-transparent px-1 py-px font-mono text-[0.6875rem] text-fg-mute hover:text-fg-soft"
              :aria-label="`Copy task id ${task.id}`"
              :title="`Copy task id ${task.id}`"
              @click="copyTaskId"
            >
              {{ modalCopiedId ? 'copied' : `#${shortId(task.id)}` }}
            </button>
          </div>
          <p v-if="pullRequest.error.value" class="text-xs text-fg-mute break-words" data-testid="task-pr-load-error">
            Could not read the pull request's state: {{ pullRequest.error.value }}
          </p>
        </div>
        <button type="button" aria-label="Close" class="bg-transparent border-none text-fg-mute text-2xl cursor-pointer px-1 leading-none hover:text-fg" title="Close (Esc)" @click="emit('close')">
          &times;
        </button>
      </header>

      <nav role="tablist" aria-label="Task details" class="flex overflow-x-auto border-b border-line flex-shrink-0" @keydown="onKeydown">
        <button
          v-for="key in tabs"
          :key="key"
          v-bind="tabAttrs(key)"
          type="button"
          class="shrink-0 px-4 py-2.5 text-xs font-semibold focus-visible:-outline-offset-2! bg-transparent border-none border-b-2 border-transparent cursor-pointer hover:text-fg-soft transition-colors"
          :class="activeTab === key ? 'text-accent border-accent' : 'text-fg-mute'"
          @click="select(key)"
        >
          {{ tabLabel(key) }}
        </button>
      </nav>

      <div class="flex-1 min-h-0 overflow-y-auto" v-bind="panelAttrs(activeTab)">
        <!-- Tall enough that the bar's menu fits into the dialog above it. -->
        <div class="min-h-48">
          <TaskOverviewTab v-if="activeTab === 'overview'" />
          <TaskChangesTab v-else-if="activeTab === 'changes'" :key="task.id" :task-id="task.id" />
          <TaskActivityTab v-else-if="activeTab === 'activity'" />
          <TaskDetailsTab v-else-if="activeTab === 'details'" @navigate-task="id => emit('navigateTask', id)" />
        </div>
      </div>

      <TaskOutcomeBar v-if="showsOutcome || canRequestChanges" :key="task.id" @requested="onChangesRequested" />
      <TaskNextStep
        v-if="!showsOutcome"
        @open-chat="t => emit('openChat', t)"
        @open-session="agent => emit('navigate', agent)"
        @open-plan="id => emit('navigateTask', id)"
      />
      <PluginSlot name="task-modal-footer" :ctx="{ task }" />
    </template>
  </AppModal>
</template>
