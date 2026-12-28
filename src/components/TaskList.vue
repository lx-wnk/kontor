<script setup lang="ts">
import type { TaskInfo } from '../types'

defineProps<{ tasks: TaskInfo[] }>()

function statusIcon(status: string): string {
  switch (status) {
    case 'completed': return '✓'
    case 'in_progress': return '●'
    default: return '○'
  }
}
</script>

<template>
  <ul class="list-none p-0 m-0">
    <li
      v-for="task in tasks"
      :key="task.id"
      class="flex items-baseline gap-2 py-0.5"
      :class="task.status === 'completed' ? 'text-fg-mute' : 'text-fg'"
    >
      <span class="w-3.5 shrink-0 text-center" :class="task.status === 'pending' ? 'text-fg-mute' : 'text-success-text'" role="img" :aria-label="task.status.replace('_', ' ')">{{ statusIcon(task.status) }}</span>
      <span class="min-w-0 break-words">{{ task.subject }}</span>
    </li>
  </ul>
</template>
