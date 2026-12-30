<script setup lang="ts">
import type { ProjectCheck, StageRun } from '@/types'
import type { ChipTone } from '@/utils/statusColors'
import { computed } from 'vue'
import AppChip from '@/components/ui/AppChip.vue'

const props = defineProps<{ run: StageRun }>()

const STATES: Record<ProjectCheck['status'] | 'stopped', { tone: ChipTone, label: string }> = {
  running: { tone: 'info', label: 'running' },
  passed: { tone: 'success', label: 'passed' },
  failed: { tone: 'danger', label: 'failed' },
  error: { tone: 'warning', label: 'could not run' },
  stopped: { tone: 'neutral', label: 'stopped' },
}

const check = computed(() => props.run.checkResult!)
// A run that ended before its check did was stopped.
const state = computed(() => STATES[check.value.status === 'running' && props.run.status !== 'running' ? 'stopped' : check.value.status])
const seconds = computed(() => check.value.endedAt
  ? Math.round((Date.parse(check.value.endedAt) - Date.parse(check.value.startedAt)) / 1000)
  : null)
</script>

<template>
  <div data-testid="project-check" class="text-[0.6875rem] text-fg-mute">
    <div class="flex items-center gap-2 flex-wrap">
      <span class="font-semibold text-fg-soft">Project check, run by Kontor</span>
      <span v-if="seconds !== null">{{ seconds }} s</span>
      <AppChip :tone="state.tone" mono uppercase class="ml-auto">
        {{ state.label }}
      </AppChip>
    </div>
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
