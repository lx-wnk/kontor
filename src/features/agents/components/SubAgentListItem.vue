<script setup lang="ts">
import type { SubAgent } from '@/types'
import { computed } from 'vue'
import { formatUptime } from '@/utils/format'

const props = defineProps<{ subagent: SubAgent }>()
defineEmits<{ open: [subagent: SubAgent] }>()

const state = computed(() => {
  const time = formatUptime(props.subagent.durationSeconds)
  return props.subagent.status === 'active' ? `Working for ${time}` : `Done after ${time}`
})
</script>

<template>
  <button
    type="button"
    class="flex w-full items-baseline gap-2 rounded-md px-2 py-1 text-left hover:bg-raised"
    :aria-label="`Open subagent ${subagent.id} transcript`"
    data-testid="subagent-open"
    @click="$emit('open', subagent)"
  >
    <span class="mono-small shrink-0 text-fg-soft">{{ ['subagent', 'unknown'].includes(subagent.type) ? subagent.id.substring(0, 16) : subagent.type }}</span>
    <span class="small min-w-0 flex-1 truncate text-fg-mute">{{ state }}<template v-if="subagent.currentAction">, last tool {{ subagent.currentAction }}</template></span>
    <span aria-hidden="true" class="text-fg-mute">›</span>
  </button>
</template>
