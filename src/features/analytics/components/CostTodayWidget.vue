<script setup lang="ts">
import type { PanelState } from '@/features/cockpit'
import { computed, onMounted } from 'vue'
import { useTodayCost } from '@/composables/useTodayCost'
import { CockpitPanel } from '@/features/cockpit'
import { COST_UNKNOWN_TITLE, formatCost } from '@/utils/format'

const { todayUsd, costUnknown, start } = useTodayCost()
onMounted(start)
const state = computed<PanelState>(() => (todayUsd.value === null ? 'loading' : 'ready'))
</script>

<template>
  <CockpitPanel id="cost-today" title="Today" icon="$" :state="state">
    <template #figure>
      <span data-testid="cost-today-value" :title="costUnknown ? COST_UNKNOWN_TITLE : undefined">{{ formatCost(todayUsd ?? 0, costUnknown) }}</span>
    </template>
  </CockpitPanel>
</template>
