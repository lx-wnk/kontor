<script setup lang="ts">
import AppChip from '@/components/ui/AppChip.vue'
import { useUpdate } from '@/features/settings'

const { status, dialogOpen } = useUpdate()
</script>

<template>
  <button
    v-if="status?.available && status.latest && !status.skipped"
    type="button"
    class="text-[0.75rem] font-medium rounded-full px-2.5 py-1 bg-accent-soft text-accent hover:brightness-110 focus-visible:outline-2 focus-visible:outline-ring"
    data-testid="update-badge"
    @click="dialogOpen = true"
  >
    Kontor {{ status.latest.version }} available
    <AppChip v-if="status.latest.prerelease" tone="neutral" class="ml-1" data-testid="update-badge-rc">
      Release candidate
    </AppChip>
  </button>
</template>
