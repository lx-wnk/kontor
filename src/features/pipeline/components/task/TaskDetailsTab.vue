<script setup lang="ts">
import type { TaskAutonomy } from '@/types'
import { computed, inject, watch } from 'vue'
import GitStatusPanel from '@/components/GitStatusPanel.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import WorktreeCommandRunner from '@/components/WorktreeCommandRunner.vue'
import WorktreePanel from '@/components/WorktreePanel.vue'
import { toast } from '@/composables/useToast'
import TaskApplications from '@/features/pipeline/components/task/TaskApplications.vue'
import TaskDependenciesTab from '@/features/pipeline/components/task/TaskDependenciesTab.vue'
import TaskPermissionsTab from '@/features/pipeline/components/task/TaskPermissionsTab.vue'
import TaskSection from '@/features/pipeline/components/task/TaskSection.vue'
import TaskTicket from '@/features/pipeline/components/task/TaskTicket.vue'
import { TaskWorkKey, useInjectedTask, useInjectedTaskDetails } from '@/features/pipeline/composables/taskModalContext'
import { useTaskAssignment } from '@/features/pipeline/composables/useTaskAssignment'
import { refreshTask } from '@/features/pipeline/composables/useTasks'
import { COST_UNKNOWN_TITLE, formatCost, formatDateTime } from '@/utils/format'
import { activeRuntime, formatCents, taskRuntime } from '@/utils/taskFormat'
import { shownAutonomy, TASK_AUTONOMY_OPTIONS } from '@/utils/taskOptions'

const emit = defineEmits<{ navigateTask: [taskId: string] }>()

const task = useInjectedTask()
// Read only for a finished task; until then the branch it was given.
const work = inject(TaskWorkKey, null)
const branch = computed(() => work?.changes.changes.value?.branch || task.value?.sourceBranch)

// Worktree create/remove changes task.worktreePath; refetch so the panel and
// editor link reflect it immediately instead of waiting for the next SSE push.
async function onWorktreeChange(): Promise<void> {
  if (task.value)
    await refreshTask(task.value.id)
}

const { stageRuns, permissions, totalTokensUsed, totalCostCents, totalCostUnknown } = useInjectedTaskDetails()
const {
  projects,
  spawners,
  currentProject,
  effectiveSpawner,
  isAssigningProject,
  isAssigningSpawner,
  assignError,
  onProjectChange,
  onSpawnerChange,
} = useTaskAssignment(task)

// Surface project/spawner assignment failures as toasts.
watch(assignError, (msg) => {
  if (msg)
    toast.error(msg)
})

const runtime = computed(() => (task.value ? taskRuntime(task.value) : '—'))
const active = computed(() => activeRuntime(stageRuns.value))

async function onAutonomyChange(autonomy: TaskAutonomy): Promise<void> {
  if (!task.value)
    return
  try {
    const res = await fetch(`/api/tasks/${task.value.id}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ autonomy }),
    })
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: `HTTP ${res.status}` }))
      toast.error((err as { error?: string }).error || 'Failed to update autonomy')
    }
  }
  catch {
    toast.error('Failed to update autonomy')
  }
}

const projectAssignOptions = computed(() => [
  { value: '', label: 'None' },
  ...projects.value.map(p => ({ value: p.id, label: p.name })),
])

const spawnerAssignOptions = computed(() => [
  { value: '', label: currentProject.value?.defaultSpawnerId ? 'Project default' : 'Default' },
  ...spawners.value.map(s => ({ value: s.id, label: `${s.name}${s.builtIn ? ' (built-in)' : ''}` })),
])
</script>

<template>
  <section v-if="task" class="flex flex-col gap-4 p-5">
    <dl class="grid grid-cols-[auto_1fr] gap-y-1.5 gap-x-4 text-[0.8125rem] mb-2">
      <div class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Name
        </dt><dd class="font-mono text-xs text-fg">
          {{ task.slug }}
        </dd>
      </div>
      <div class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          CWD
        </dt><dd class="font-mono text-xs text-fg truncate">
          {{ task.cwd }}
        </dd>
      </div>
      <div v-if="task.sourceBranch" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Source
        </dt><dd class="font-mono text-xs text-fg">
          {{ task.sourceBranch }}
        </dd>
      </div>
      <div v-if="task.targetBranch" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Target
        </dt><dd class="font-mono text-xs text-fg">
          {{ task.targetBranch }}
        </dd>
      </div>
      <div class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Iter
        </dt><dd class="text-fg">
          {{ task.currentIteration ?? 0 }} / {{ task.maxIterations }}
        </dd>
      </div>
      <div class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Created
        </dt><dd class="text-fg">
          {{ formatDateTime(task.createdAt) }}
        </dd>
      </div>
      <div class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Runtime
        </dt><dd class="text-fg font-mono text-xs">
          {{ runtime }}
        </dd>
      </div>
      <div v-if="active !== '—'" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Active Runtime
        </dt><dd class="text-fg font-mono text-xs">
          {{ active }}
        </dd>
      </div>
      <div v-if="totalTokensUsed > 0" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Tokens
        </dt><dd class="text-fg font-mono text-xs">
          {{ totalTokensUsed.toLocaleString() }}
        </dd>
      </div>
      <div v-if="totalCostCents > 0 || totalCostUnknown" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Cost
        </dt><dd class="text-fg font-mono text-xs" :title="totalCostUnknown ? COST_UNKNOWN_TITLE : undefined">
          {{ totalCostUnknown ? formatCost(totalCostCents / 100, true) : formatCents(totalCostCents) }}
        </dd>
      </div>
      <div v-if="task.tokenBudget" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Token Budget
        </dt><dd class="text-fg">
          {{ task.tokenBudget.toLocaleString() }}
        </dd>
      </div>
      <div v-if="task.costBudgetCents" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Cost Budget
        </dt><dd class="text-fg">
          {{ formatCents(task.costBudgetCents) }}
        </dd>
      </div>
      <div v-if="task.parentTaskId" class="contents">
        <dt class="text-fg-mute text-[0.6875rem] uppercase tracking-[0.5px]">
          Parent
        </dt><dd class="font-mono text-xs text-fg">
          {{ task.parentTaskId }}
        </dd>
      </div>
    </dl>

    <section class="border-t border-line pt-3 flex flex-col gap-2.5">
      <h4 class="text-[0.6875rem] font-semibold uppercase tracking-[0.5px] text-fg-mute">
        Project &amp; Spawner
      </h4>
      <div class="grid grid-cols-2 gap-3">
        <div>
          <label class="block text-[0.625rem] uppercase tracking-[0.5px] text-fg-mute mb-1" :for="`task-modal-project-${task.id}`">
            Project
          </label>
          <div class="flex items-center gap-2">
            <span
              v-if="currentProject"
              class="inline-flex items-center gap-1 text-[0.625rem] font-semibold px-1.5 py-px rounded border border-transparent flex-shrink-0"
              :style="currentProject.color ? { backgroundColor: `${currentProject.color}22`, color: currentProject.color, borderColor: `${currentProject.color}55` } : {}"
              :class="!currentProject.color ? 'bg-raised text-fg-mute border-line' : ''"
            >
              <span aria-hidden="true">◫</span>{{ currentProject.name }}
            </span>
            <AppSelect
              :id="`task-modal-project-${task.id}`"
              :model-value="task.projectId ?? ''"
              :options="projectAssignOptions"
              :disabled="isAssigningProject"
              size="compact"
              class="flex-1 min-w-0"
              @update:model-value="onProjectChange"
            />
          </div>
        </div>
        <div>
          <label class="block text-[0.625rem] uppercase tracking-[0.5px] text-fg-mute mb-1" :for="`task-modal-spawner-${task.id}`">
            Spawner
          </label>
          <div class="flex items-center gap-2">
            <span
              v-if="effectiveSpawner"
              class="inline-flex items-center gap-1 text-[0.625rem] font-mono px-1.5 py-px rounded bg-raised text-fg-mute border border-line flex-shrink-0"
              :title="effectiveSpawner.description"
            >{{ effectiveSpawner.name }}</span>
            <span v-else-if="!task.spawnerId && currentProject?.defaultSpawnerId" class="text-[0.625rem] text-fg-mute italic flex-shrink-0">from project</span>
            <AppSelect
              :id="`task-modal-spawner-${task.id}`"
              :model-value="task.spawnerId ?? ''"
              :options="spawnerAssignOptions"
              :disabled="isAssigningSpawner"
              size="compact"
              class="flex-1 min-w-0"
              @update:model-value="onSpawnerChange"
            />
          </div>
        </div>
      </div>
    </section>

    <section class="border-t border-line pt-3 flex flex-col gap-1.5">
      <label class="text-[0.6875rem] uppercase tracking-[0.5px] text-fg-mute font-semibold" :for="`task-modal-autonomy-${task.id}`">
        Autonomy
      </label>
      <AppSelect
        :id="`task-modal-autonomy-${task.id}`"
        :model-value="shownAutonomy(task.autonomy)"
        :options="TASK_AUTONOMY_OPTIONS"
        data-testid="task-autonomy-select"
        size="compact"
        @update:model-value="onAutonomyChange"
      />
    </section>

    <TaskTicket :key="`ticket-${task.id}`" />

    <TaskApplications :key="`applications-${task.id}`" />

    <WorktreePanel
      :task-id="task.id"
      :worktree-path="task.worktreePath ?? null"
      :active="!!task"
      @change="onWorktreeChange"
    />

    <p v-if="!task.worktreePath && branch" class="text-xs text-fg-mute" data-testid="task-branch">
      Branch <code class="break-all font-mono text-fg-soft">{{ branch }}</code>, without a worktree
    </p>

    <div>
      <!-- Without a worktree both would look at, and run in, the user's own checkout. -->
      <TaskSection v-if="task.worktreePath" title="Git status and commands">
        <GitStatusPanel :task-id="task.id" />
        <WorktreeCommandRunner :task-id="task.id" class="mt-2" />
      </TaskSection>
      <TaskSection :title="`Permissions (${permissions.length})`">
        <TaskPermissionsTab />
      </TaskSection>
      <TaskSection title="Dependencies">
        <TaskDependenciesTab @navigate-task="id => emit('navigateTask', id)" />
      </TaskSection>
    </div>
  </section>
</template>
