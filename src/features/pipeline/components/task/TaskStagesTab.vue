<script setup lang="ts">
import AppChip from '@/components/ui/AppChip.vue'
import ProjectCheckResult from '@/features/pipeline/components/ProjectCheckResult.vue'
import StageOutputView from '@/features/pipeline/components/StageOutputView.vue'
import { useInjectedTaskDetails } from '@/features/pipeline/composables/taskModalContext'
import { useStageInjections } from '@/features/pipeline/composables/useStageInjections'
import { formatDateTime } from '@/utils/format'
import { runStatusTone } from '@/utils/statusColors'

const { stageRuns } = useInjectedTaskDetails()
const { byStageRun, loading, denied, error } = useStageInjections(stageRuns)
</script>

<template>
  <section class="p-5">
    <div v-if="denied" data-testid="stage-injection-denied" role="alert" class="rounded border border-warning-line bg-warning-soft text-warning-text px-3 py-2 text-[0.6875rem] mb-2">
      <strong>{{ denied }}</strong>
      <span class="block mt-0.5">
        Memory pushes are hidden for every run in this tab. Most likely cause: <code>memory.read</code> is not granted at <strong>global</strong> scope — this route always checks the global context, so a project-scoped grant does not cover it. A rate limit, an unanswered ask, or a failed read of the grant store answers 403 the same way.
      </span>
    </div>
    <div v-else-if="error" data-testid="stage-injection-error" role="alert" class="rounded border border-danger-line bg-danger-soft text-danger-text px-3 py-2 text-[0.6875rem] mb-2">
      {{ error }}
    </div>
    <div v-else-if="loading" data-testid="stage-injection-loading" role="status" class="text-fg-mute text-[0.6875rem] mb-2">
      Checking memory pushes...
    </div>
    <div v-if="stageRuns.length === 0" class="text-fg-mute text-xs text-center py-8">
      No stage runs yet.
    </div>
    <div v-for="run in stageRuns" v-else :key="run.id" :data-testid="`stage-run-${run.id}`" class="px-3 py-2.5 bg-app rounded-md mb-2">
      <div class="flex items-center gap-2.5 mb-1">
        <span class="font-semibold text-xs text-fg">{{ run.stage }}</span>
        <span class="font-mono text-[0.6875rem] text-fg-mute">iter {{ run.iteration }}</span>
        <AppChip :tone="runStatusTone(run.status)" mono uppercase class="ml-auto">
          {{ run.status }}
        </AppChip>
      </div>
      <div v-if="run.sessionName" class="text-[0.6875rem] text-fg-mute mt-0.5">
        session: <code>{{ run.sessionName }}</code>
      </div>
      <div class="text-[0.6875rem] text-fg-mute mt-0.5">
        started {{ formatDateTime(run.startedAt) }} · ended {{ formatDateTime(run.endedAt) }}
      </div>
      <div v-if="run.output" class="mt-1.5 text-[0.6875rem]">
        <StageOutputView :stage="run.stage" :output="run.output" :status="run.status" />
      </div>
      <ProjectCheckResult v-if="run.checkResult" :run="run" class="mt-2" />
      <ProjectCheckResult v-if="run.tryResult" :run="run" try-out class="mt-2" />
      <!-- Absence is otherwise rendered as nothing, which reads the same as
           "this tab does not show memory pushes at all". Only said once the
           answer is actually in: while loading, or under a tab-level denial or
           error, the row's silence has a different cause already named above. -->
      <div
        v-if="!loading && !denied && !error && !(byStageRun[run.id] ?? []).length"
        :data-testid="`stage-injection-none-${run.id}`"
        class="mt-1.5 text-[0.6875rem] text-fg-mute"
      >
        no memory push
      </div>
      <div
        v-for="inj in (byStageRun[run.id] ?? [])"
        :key="inj.id"
        :data-testid="`stage-injection-${inj.id}`"
        class="mt-1.5 text-[0.6875rem] text-fg-mute flex flex-wrap items-center gap-x-3 gap-y-1"
      >
        <span>memory push: <strong class="text-fg">{{ inj.entryIds.length }} entries</strong></span>
        <span>{{ inj.charsUsed }} / {{ inj.charBudget }} chars</span>
        <span>from {{ inj.candidateCount }} candidates</span>
      </div>
    </div>
  </section>
</template>
