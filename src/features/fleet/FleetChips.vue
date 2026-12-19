<script setup lang="ts">
import type { FleetFilter } from '@/utils/agentGroup'
import { ref } from 'vue'
import { FLEET_FILTERS } from '@/utils/agentGroup'

defineProps<{
  modelValue: FleetFilter
  counts: Record<FleetFilter, number>
}>()
const emit = defineEmits<{ 'update:modelValue': [value: FleetFilter] }>()
const root = ref<HTMLElement | null>(null)
defineExpose({ focusAll: () => root.value?.querySelector<HTMLElement>('[data-testid="fleet-chip-all"]')?.focus() })
</script>

<template>
  <div ref="root" role="group" aria-label="Filter sessions" class="fleet-chips" data-testid="fleet-chips">
    <button
      v-for="filter in FLEET_FILTERS"
      :key="filter.value"
      type="button"
      class="k-chip"
      :data-testid="`fleet-chip-${filter.value}`"
      :aria-pressed="filter.value === modelValue"
      @click="emit('update:modelValue', filter.value)"
    >
      {{ filter.label }}
      <span class="k-count" :class="{ 'k-count--signal': filter.value === 'needsYou' && counts.needsYou > 0 }">{{ counts[filter.value] }}</span>
    </button>
  </div>
</template>
