<script setup lang="ts">
import { inject } from 'vue'
import AppChip from '@/components/ui/AppChip.vue'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { useUpdate } from '@/features/settings'

const { status } = useUpdate()
const openSettings = inject(OPEN_SETTINGS, undefined)
</script>

<template>
  <button
    v-if="status?.available && status.latest"
    type="button"
    class="text-[0.75rem] font-medium rounded-full px-2.5 py-1 bg-accent-soft text-accent hover:brightness-110 focus-visible:outline-2 focus-visible:outline-ring"
    data-testid="update-badge"
    @click="openSettings?.('updates')"
  >
    Kontor {{ status.latest.version }} available
    <AppChip v-if="status.latest.prerelease" tone="neutral" class="ml-1" data-testid="update-badge-rc">
      Release candidate
    </AppChip>
  </button>
</template>
