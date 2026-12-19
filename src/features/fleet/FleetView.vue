<script setup lang="ts">
import type { PermissionItem } from '@/composables/usePendingPermissions'
import type { PermissionDecision } from '@/features/pipeline'
import { DashboardView } from '@/features/cockpit'

// Stub until the Fleet stream lands: today's dashboard, so the app stays usable.
// Cloud sessions return inside Fleet (R6).
defineProps<{
  permissionItems: PermissionItem[]
  focusedSessionId: string | null
}>()
const emit = defineEmits<{
  approve: [taskId: string, ids: string[], remember: boolean]
  deny: [taskId: string, ids: string[]]
  decide: [taskId: string, ids: string[], decision: PermissionDecision]
}>()
</script>

<template>
  <div data-testid="fleet-view" class="flex flex-1 flex-col">
    <DashboardView
      :permission-items="permissionItems"
      :focused-session-id="focusedSessionId"
      @approve="(taskId, ids, remember) => emit('approve', taskId, ids, remember)"
      @deny="(taskId, ids) => emit('deny', taskId, ids)"
      @decide="(taskId, ids, decision) => emit('decide', taskId, ids, decision)"
    />
  </div>
</template>
