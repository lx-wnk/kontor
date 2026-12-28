<script setup lang="ts">
import type { HookEvent } from '../types'

defineProps<{ events: HookEvent[] }>()

function formatTime(at: string): string {
  if (!at)
    return ''
  const d = new Date(at)
  return Number.isNaN(d.getTime()) ? at : d.toLocaleTimeString()
}
</script>

<template>
  <ul class="flex flex-col gap-1">
    <li
      v-for="(event, i) in events"
      :key="`${i}-${event.at}`"
      class="flex flex-wrap items-baseline gap-x-2 text-[0.75rem]"
    >
      <span class="font-mono text-fg-mute">{{ event.type || 'event' }}</span>
      <span v-if="event.tool" class="font-mono text-fg-soft">{{ event.tool }}</span>
      <span class="ml-auto text-fg-mute tabular-nums">{{ formatTime(event.at) }}</span>
      <span v-if="event.summary" class="w-full truncate text-fg-mute" :title="event.summary">{{ event.summary }}</span>
    </li>
  </ul>
</template>
