<script setup lang="ts">
import type { PipelineStage } from '@/types'
import { computed } from 'vue'
import AppChip from '@/components/ui/AppChip.vue'
import { AgentChatStream } from '@/features/agents'
import ProjectCheckResult from '@/features/pipeline/components/ProjectCheckResult.vue'
import RefineStatusPanel from '@/features/pipeline/components/RefineStatusPanel.vue'
import StageOutputView from '@/features/pipeline/components/StageOutputView.vue'
import TaskSection from '@/features/pipeline/components/task/TaskSection.vue'
import { useInjectedTask, useInjectedTaskConcept, useInjectedTaskDetails } from '@/features/pipeline/composables/taskModalContext'
import { formatDateTime } from '@/utils/format'
import { STAGE_LABELS } from '@/utils/stageLabels'
import { runStatusLabel, runStatusTone } from '@/utils/statusColors'

const task = useInjectedTask()
const { stageRuns, latestStageRun, latestRunError, latestRunAgentMessage, sessionAgentText, sessionAgentTextLoading, pipelineAgent } = useInjectedTaskDetails()
const { spec, plan, lastReply, phases } = useInjectedTaskConcept()

// Only of the newest implementation: an older result says nothing about the work as it is now.
const implementation = computed(() => stageRuns.value.filter(r => r.stage === 'implementation').at(-1))

// A run that has nothing to show yet only repeats the bar below. The run of a backlog task waits for its refinement.
const showsRun = computed(() => task.value?.currentStage !== 'backlog' && !!(
  latestStageRun.value?.status === 'running' || latestStageRun.value?.output || latestRunError.value
  || latestRunAgentMessage.value || sessionAgentText.value || sessionAgentTextLoading.value
))
</script>

<template>
  <section v-if="task" class="flex flex-col gap-4 p-5">
    <div
      v-if="task.prError"
      class="bg-warning-soft border border-warning-line rounded-md px-3.5 py-3"
      data-testid="task-pr-error"
    >
      <h3 class="text-[0.6875rem] uppercase tracking-[0.5px] text-warning-text font-semibold mb-1.5 flex items-center gap-1.5">
        <span aria-hidden="true">⚠</span> Pull request not created
      </h3>
      <p class="text-[0.75rem] text-fg-soft leading-relaxed break-words">
        The branch was pushed, but GitHub has no pull request for it: {{ task.prError }}
      </p>
    </div>

    <RefineStatusPanel
      v-if="task.currentStage === 'backlog'"
      :status="task.refineStatus ?? 'none'"
      :error="task.refineError ?? null"
      :last-output="lastReply"
      :completed-phases="phases"
    />

    <div v-if="latestStageRun && showsRun" class="rounded-md border border-line bg-app px-3.5 py-3">
      <div class="text-[0.6875rem] uppercase tracking-[0.5px] text-fg-mute font-semibold mb-2">
        Latest run
      </div>
      <div class="flex items-center gap-2 flex-wrap mb-2">
        <span class="font-mono text-[0.6875rem] uppercase bg-raised text-fg-mute px-2 py-0.5 rounded font-semibold">{{ STAGE_LABELS[latestStageRun.stage as PipelineStage] ?? latestStageRun.stage }}</span>
        <span class="text-[0.6875rem] text-fg-mute font-mono">iter {{ latestStageRun.iteration }}</span>
        <AppChip :tone="runStatusTone(latestStageRun.status)" mono uppercase class="ml-auto">
          {{ runStatusLabel(latestStageRun.status) }}
        </AppChip>
        <span class="text-[0.6875rem] text-fg-mute ml-auto">
          {{ formatDateTime(latestStageRun.startedAt) }}
          <template v-if="latestStageRun.endedAt"> → {{ formatDateTime(latestStageRun.endedAt) }}</template>
        </span>
      </div>
      <AgentChatStream
        v-if="latestStageRun.status === 'running' && pipelineAgent"
        :agent="pipelineAgent"
        :local-messages="[]"
        class="border-t border-line mt-2 pt-3 min-h-[200px] max-h-[40dvh] px-0 py-3"
      />
      <template v-else>
        <div v-if="latestRunError" class="mt-2 rounded-md bg-danger-soft border border-danger-line px-3 py-2 flex items-start gap-2">
          <span class="text-danger-text text-sm leading-none mt-0.5">✗</span>
          <p class="text-xs text-danger-text font-mono leading-relaxed whitespace-pre-wrap break-words">
            {{ latestRunError }}
          </p>
        </div>

        <div v-if="latestRunAgentMessage" class="mt-2">
          <div class="text-[0.6875rem] uppercase tracking-[0.5px] text-fg-mute mb-1">
            Agent output
          </div>
          <pre class="font-mono text-[0.6875rem] bg-card rounded px-3 py-2.5 whitespace-pre-wrap break-words max-h-[300px] overflow-y-auto text-fg-mute leading-relaxed">{{ latestRunAgentMessage }}</pre>
        </div>

        <div v-else-if="sessionAgentText || sessionAgentTextLoading" class="mt-2">
          <div class="text-[0.6875rem] uppercase tracking-[0.5px] text-fg-mute mb-1">
            Agent output
          </div>
          <div v-if="sessionAgentTextLoading" class="text-[0.6875rem] text-fg-mute animate-pulse">
            Loading…
          </div>
          <pre v-else class="font-mono text-[0.6875rem] bg-card rounded px-3 py-2.5 whitespace-pre-wrap break-words max-h-[400px] overflow-y-auto text-fg-mute leading-relaxed">{{ sessionAgentText }}</pre>
        </div>

        <div v-else-if="latestStageRun.status === 'running' && !task.checkRunning && !task.tryRunning" class="mt-2 text-[0.6875rem] text-fg-mute animate-pulse">
          Agent is running…
        </div>

        <details v-else-if="latestStageRun.output && !latestRunError" class="mt-1.5">
          <summary class="cursor-pointer text-[0.6875rem] text-fg-mute py-0.5 select-none hover:text-fg-soft">
            Stage output
          </summary>
          <StageOutputView :stage="latestStageRun.stage" :output="latestStageRun.output" :status="latestStageRun.status" />
        </details>
      </template>
    </div>

    <ProjectCheckResult v-if="implementation?.tryResult" :run="implementation" try-out picture class="rounded-md border border-line bg-app px-3.5 py-3" />
    <ProjectCheckResult v-if="implementation?.checkResult" :run="implementation" class="rounded-md border border-line bg-app px-3.5 py-3" />

    <p v-if="!task.description && !spec && !plan && !latestStageRun" class="small muted" data-testid="overview-empty">
      This task has only a title so far.
    </p>

    <div v-else>
      <TaskSection v-if="task.description" :key="`request-${task.id}`" title="What was asked" open class="first:border-t-0">
        <p class="whitespace-pre-wrap break-words text-[0.8125rem] leading-relaxed text-fg-soft">
          {{ task.description }}
        </p>
      </TaskSection>
      <TaskSection v-if="spec || plan" :key="`concept-${task.id}`" title="Spec and plan" :open="task.currentStage === 'backlog'" data-testid="concept-viewer">
        <div class="flex flex-col gap-2">
          <div v-if="spec">
            <div class="text-[0.6875rem] uppercase tracking-[0.5px] text-fg-mute mb-1">
              Spec
            </div>
            <pre class="font-mono text-[0.6875rem] bg-card rounded px-3 py-2.5 whitespace-pre-wrap break-words max-h-[300px] overflow-y-auto text-fg leading-relaxed">{{ spec }}</pre>
          </div>
          <div v-if="plan">
            <div class="text-[0.6875rem] uppercase tracking-[0.5px] text-fg-mute mb-1">
              Plan
            </div>
            <pre class="font-mono text-[0.6875rem] bg-card rounded px-3 py-2.5 whitespace-pre-wrap break-words max-h-[300px] overflow-y-auto text-fg leading-relaxed">{{ plan }}</pre>
          </div>
        </div>
      </TaskSection>
    </div>
  </section>
</template>
