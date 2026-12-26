<script setup lang="ts">
import type { Agent, PipelineTask } from '@/types'
import { useIntervalFn } from '@vueuse/core'
import { computed, nextTick, provide, ref, watch } from 'vue'
import AuditLogTab from '@/components/AuditLogTab.vue'
import AppChip from '@/components/ui/AppChip.vue'
import AppModal from '@/components/ui/AppModal.vue'
import { useCheckpoints } from '@/composables/useCheckpoints'
import { useCopyId } from '@/composables/useCopyId'
import { useRovingTabList } from '@/composables/useRovingTabList'
import CheckpointTimeline from '@/features/pipeline/components/task/CheckpointTimeline.vue'
import CoordinationTab from '@/features/pipeline/components/task/CoordinationTab.vue'
import TaskChangesTab from '@/features/pipeline/components/task/TaskChangesTab.vue'
import TaskCostTab from '@/features/pipeline/components/task/TaskCostTab.vue'
import TaskDependenciesTab from '@/features/pipeline/components/task/TaskDependenciesTab.vue'
import TaskFooter from '@/features/pipeline/components/task/TaskFooter.vue'
import TaskOutcomeBar from '@/features/pipeline/components/task/TaskOutcomeBar.vue'
import TaskOverviewTab from '@/features/pipeline/components/task/TaskOverviewTab.vue'
import TaskPermissionsTab from '@/features/pipeline/components/task/TaskPermissionsTab.vue'
import TaskStagesTab from '@/features/pipeline/components/task/TaskStagesTab.vue'
import { TaskActionsKey, TaskDetailsKey, TaskRefKey, TaskWorkKey } from '@/features/pipeline/composables/taskModalContext'
import { useLineComments } from '@/features/pipeline/composables/useLineComments'
import { usePipelineConfig } from '@/features/pipeline/composables/usePipelineConfig'
import { useTaskActions } from '@/features/pipeline/composables/useTaskActions'
import { useTaskChanges } from '@/features/pipeline/composables/useTaskChanges'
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

const { stageRuns, permissions, isFailedRun, isTerminal } = details

const { copy: copyTaskId, copied: modalCopiedId } = useCopyId(() => props.task?.id ?? '')

const { retryChip, isRetryQueued } = usePipelineConfig()
const modalRetrySecondsLeft = ref(0)
useIntervalFn(() => {
  modalRetrySecondsLeft.value = secondsUntil(props.task?.nextRetryAt)
}, 1000, { immediate: true })
const modalRetryChipInfo = computed(() => task.value?.autoRetryCount == null
  ? null
  : retryChip(task.value.latestStageRunStatus, task.value.autoRetryCount, modalRetrySecondsLeft.value))

const TABS = ['overview', 'changes', 'stages', 'cost', 'permissions', 'dependencies', 'audit', 'coordination', 'checkpoints'] as const
const TAB_LABELS: Record<typeof TABS[number], string> = {
  overview: 'Overview',
  changes: 'Changes',
  stages: 'Stages',
  cost: 'Cost',
  permissions: 'Permissions',
  dependencies: 'Dependencies',
  audit: 'Audit',
  coordination: 'Coordination',
  checkpoints: 'Checkpoints',
}

const isJob = computed(() => task.value?.kind === 'job')
// A job works directly in its folder, so its changes can't be told from the user's.
const tabs = computed(() => TABS.filter(key => key !== 'changes' || !isJob.value))

const { checkpoints, loading: checkpointsLoading, reverting: checkpointReverting, revert: revertCheckpoint } = useCheckpoints(computed(() => task.value?.id ?? null))
const { activeTab, tabAttrs, panelAttrs, onKeydown, select } = useRovingTabList(tabs, { idPrefix: 'task-modal', initial: 'overview' })

const comments = useLineComments(task)
const showsOutcome = computed(() => isTerminal.value && !isJob.value)
// Stopped in a stage that writes or checks code: a change request can go out next to the usual actions.
const hasRequest = ref(false)
// Once begun it stays on offer, so that emptying the message does not take the field away.
watch([() => props.task?.id, () => comments.count.value > 0 || comments.drafts.value.message !== ''], ([id, begun], prev) => {
  hasRequest.value = begun || (hasRequest.value && id === prev[0])
}, { immediate: true, flush: 'post' }) // after the drafts of a newly opened task were read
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

function tabLabel(key: typeof TABS[number]): string {
  if (key === 'changes' && comments.count.value)
    return `Changes (${comments.count.value})`
  if (key === 'stages')
    return `Stages (${stageRuns.value.length})`
  if (key === 'permissions')
    return `Permissions (${permissions.value.length})`
  return TAB_LABELS[key]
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
      <header class="flex items-center justify-between px-5 py-4 border-b border-line">
        <div class="flex items-center gap-2.5 flex-wrap">
          <AppChip :tone="stageTone(task.currentStage ?? '')" mono uppercase>
            {{ task.currentStage ? (STAGE_LABELS[task.currentStage] ?? task.currentStage) : '' }}
          </AppChip>
          <AppChip v-if="isFailedRun" tone="danger" mono uppercase :bordered="false" class="ml-auto" title="Latest stage run failed">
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
          <span class="font-mono text-xs text-info-text">{{ task.slug }}</span>
          <button
            type="button"
            class="font-mono text-[0.625rem] px-1.5 py-px rounded border bg-raised text-fg-mute border-line hover:text-fg-soft hover:border-fg-mute transition-colors focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent flex-shrink-0"
            :aria-label="`Copy task id ${task.id}`"
            :title="modalCopiedId ? 'Copied!' : task.id"
            @click="copyTaskId"
          >
            {{ modalCopiedId ? 'copied' : task.id }}
          </button>
          <h2 :id="`task-modal-title-${task.id}`" class="text-lg font-semibold text-fg">
            {{ task.title }}
          </h2>
          <p v-if="pullRequest.error.value" class="basis-full text-xs text-fg-mute break-words" data-testid="task-pr-load-error">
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
        <TaskOverviewTab v-if="activeTab === 'overview'" @open-chat="t => emit('openChat', t)" />
        <TaskChangesTab v-else-if="activeTab === 'changes'" :key="task.id" :task-id="task.id" />
        <TaskStagesTab v-else-if="activeTab === 'stages'" />
        <TaskCostTab v-else-if="activeTab === 'cost'" />
        <TaskPermissionsTab v-else-if="activeTab === 'permissions'" />
        <TaskDependenciesTab v-else-if="activeTab === 'dependencies'" @navigate-task="id => emit('navigateTask', id)" />
        <section v-else-if="activeTab === 'audit'" class="p-5">
          <AuditLogTab :task-id="task.id" />
        </section>
        <CoordinationTab v-else-if="activeTab === 'coordination'" />
        <CheckpointTimeline
          v-else-if="activeTab === 'checkpoints'"
          :task-id="task.id"
          :checkpoints="checkpoints"
          :loading="checkpointsLoading"
          :reverting="checkpointReverting"
          @revert="revertCheckpoint"
        />
      </div>

      <TaskOutcomeBar v-if="showsOutcome || canRequestChanges" :key="task.id" @requested="onChangesRequested" />
      <TaskFooter v-if="!showsOutcome" />
      <PluginSlot name="task-modal-footer" :ctx="{ task }" />
    </template>
  </AppModal>
</template>
