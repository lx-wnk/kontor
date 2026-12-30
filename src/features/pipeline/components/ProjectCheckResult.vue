<script setup lang="ts">
import type { ProjectCheck, StageRun } from '@/types'
import type { ChipTone } from '@/utils/statusColors'
import { computed } from 'vue'
import AppChip from '@/components/ui/AppChip.vue'

/** The project's check, or with `tryOut` the start of its app. `picture` also shows what that gave: only the newest run of a task has one. */
const props = defineProps<{ run: StageRun, tryOut?: boolean, picture?: boolean }>()

const STATES: Record<ProjectCheck['status'] | 'stopped', { tone: ChipTone, label: string }> = {
  running: { tone: 'info', label: 'running' },
  passed: { tone: 'success', label: 'passed' },
  failed: { tone: 'danger', label: 'failed' },
  error: { tone: 'warning', label: 'could not run' },
  stopped: { tone: 'neutral', label: 'stopped' },
}

// A picture says that the app starts, not that it is right.
const TRY_LABELS: Partial<Record<keyof typeof STATES, string>> = { passed: 'started', failed: 'did not start', error: 'no picture' }

const check = computed(() => (props.tryOut ? props.run.tryResult : props.run.checkResult)!)
// A run that ended before its check did was stopped.
const state = computed(() => {
  const key = check.value.status === 'running' && props.run.status !== 'running' ? 'stopped' : check.value.status
  return { ...STATES[key], ...(props.tryOut && TRY_LABELS[key] ? { label: TRY_LABELS[key] } : {}) }
})
const seconds = computed(() => check.value.endedAt
  ? Math.round((Date.parse(check.value.endedAt) - Date.parse(check.value.startedAt)) / 1000)
  : null)
const picture = computed(() => props.tryOut && props.picture && check.value.status === 'passed'
  ? `/api/tasks/${props.run.taskId}/screenshot?v=${encodeURIComponent(check.value.endedAt ?? '')}`
  : null)
</script>

<template>
  <div :data-testid="tryOut ? 'try-out' : 'project-check'" class="text-[0.6875rem] text-fg-mute">
    <div class="flex items-center gap-2 flex-wrap">
      <span class="font-semibold text-fg-soft">{{ tryOut ? 'App, started by Kontor' : 'Project check, run by Kontor' }}</span>
      <code v-if="check.path">{{ check.path }}</code>
      <span v-if="seconds !== null">{{ seconds }} s</span>
      <AppChip :tone="state.tone" mono uppercase class="ml-auto">
        {{ state.label }}
      </AppChip>
    </div>
    <a v-if="picture" :href="picture" target="_blank" rel="noopener" class="block mt-2" title="Open the picture in full size">
      <img :src="picture" :alt="`The app at ${check.path}`" class="w-full rounded border border-line" style="aspect-ratio: 8 / 5">
    </a>
    <code class="block mt-1 break-all">{{ check.command }}</code>
    <p v-if="check.detail" class="mt-1 break-words">
      {{ check.detail }}
    </p>
    <details v-if="check.output" class="mt-1" :open="check.status === 'failed'">
      <summary class="cursor-pointer py-0.5 select-none hover:text-fg-soft">
        Output
      </summary>
      <pre class="font-mono bg-card rounded px-3 py-2.5 whitespace-pre-wrap break-words max-h-[300px] overflow-y-auto leading-relaxed" tabindex="0">{{ check.output }}</pre>
    </details>
  </div>
</template>
