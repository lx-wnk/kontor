<script setup lang="ts">
import { computed } from 'vue'
import AppButton from './AppButton.vue'

const props = defineProps<{ total: number, limit: number, offset: number }>()
const emit = defineEmits<{ page: [offset: number] }>()

const from = computed(() => props.total === 0 ? 0 : props.offset + 1)
const to = computed(() => Math.min(props.offset + props.limit, props.total))
</script>

<template>
  <div class="flex items-center justify-end gap-2 mt-3 text-xs text-fg-mute">
    <span>{{ from }}–{{ to }} of {{ total }}</span>
    <AppButton size="sm" data-testid="page-prev" :disabled="offset <= 0" @click="emit('page', Math.max(0, offset - limit))">
      Previous
    </AppButton>
    <AppButton size="sm" data-testid="page-next" :disabled="offset + limit >= total" @click="emit('page', offset + limit)">
      Next
    </AppButton>
  </div>
</template>
