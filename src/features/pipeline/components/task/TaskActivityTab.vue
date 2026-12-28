<script setup lang="ts">
import { computed } from 'vue'
import AuditLogTab from '@/components/AuditLogTab.vue'
import { useCheckpoints } from '@/composables/useCheckpoints'
import CheckpointTimeline from '@/features/pipeline/components/task/CheckpointTimeline.vue'
import CoordinationTab from '@/features/pipeline/components/task/CoordinationTab.vue'
import TaskCostTab from '@/features/pipeline/components/task/TaskCostTab.vue'
import TaskSection from '@/features/pipeline/components/task/TaskSection.vue'
import TaskStagesTab from '@/features/pipeline/components/task/TaskStagesTab.vue'
import { useInjectedTask } from '@/features/pipeline/composables/taskModalContext'

const task = useInjectedTask()
const { checkpoints, loading, reverting, revert } = useCheckpoints(computed(() => task.value?.id ?? null))
</script>

<template>
  <div v-if="task" class="px-5 pb-5">
    <TaskSection title="Stages" open class="border-t-0">
      <TaskStagesTab />
    </TaskSection>
    <TaskSection title="Cost">
      <TaskCostTab />
    </TaskSection>
    <TaskSection title="Checkpoints">
      <CheckpointTimeline :task-id="task.id" :checkpoints="checkpoints" :loading="loading" :reverting="reverting" @revert="revert" />
    </TaskSection>
    <TaskSection title="Audit log">
      <AuditLogTab :task-id="task.id" hide-title />
    </TaskSection>
    <TaskSection title="Coordination">
      <CoordinationTab />
    </TaskSection>
  </div>
</template>
