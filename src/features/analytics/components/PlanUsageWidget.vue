<script setup lang="ts">
import type { PanelState } from '@/features/cockpit'
import { computed } from 'vue'
import { usePlanUsage } from '@/composables/usePlanUsage'
import { CockpitPanel } from '@/features/cockpit'

const EMPTY_MESSAGE = 'No plan usage data. Wire the statusline hook to see rate limits.'
const WARN_PCT = 90

const { rows, loaded, failed } = usePlanUsage()

const state = computed<PanelState>(() => {
  if (!loaded.value)
    return failed.value ? 'failed' : 'loading'
  return rows.value.length ? 'ready' : 'empty'
})
</script>

<template>
  <CockpitPanel
    id="plan-usage"
    title="Plan usage"
    icon="%"
    :state="state"
    :message="state === 'empty' ? EMPTY_MESSAGE : undefined"
  >
    <ul class="flex flex-col gap-3">
      <li
        v-for="row in rows"
        :key="row.dir"
        data-testid="plan-usage-row"
        class="flex flex-col gap-1 text-[0.75rem]"
        :class="{ 'stale opacity-60': row.stale }"
      >
        <div class="flex items-baseline justify-between gap-2">
          <span class="truncate font-medium text-fg" :title="row.dir">{{ row.name }}</span>
          <span class="shrink-0 text-fg-mute" data-testid="plan-usage-asof">as of {{ row.asOf }}</span>
        </div>
        <div
          v-for="w in row.windows"
          :key="w.key"
          class="flex flex-wrap items-center gap-x-2"
          :data-testid="`plan-usage-${w.key}`"
        >
          <span class="w-8 shrink-0 text-fg-mute">{{ w.label }}</span>
          <template v-if="w.present">
            <div
              class="h-1.5 min-w-8 flex-1 overflow-hidden rounded-full bg-raised"
              role="progressbar"
              :aria-label="`${row.name} ${w.label} usage`"
              aria-valuemin="0"
              aria-valuemax="100"
              :aria-valuenow="Math.round(w.usedPct)"
            >
              <div class="h-full rounded-full" :class="w.usedPct >= WARN_PCT ? 'bg-warning' : 'bg-accent'" :style="{ width: `${w.usedPct}%` }" />
            </div>
            <span class="w-9 shrink-0 text-right tabular-nums text-fg" data-testid="plan-usage-pct">{{ Math.round(w.usedPct) }}%</span>
            <span class="shrink-0 tabular-nums text-fg-mute" data-testid="plan-usage-countdown">{{ w.countdown }}</span>
            <span
              v-if="w.forecast"
              class="basis-full pl-10"
              :class="w.fullAt === null ? 'text-fg-mute' : 'text-warning-text'"
              title="At the average pace since this limit window started"
              data-testid="plan-usage-forecast"
            >{{ w.forecast }}</span>
          </template>
          <span v-else class="text-fg-mute">—</span>
        </div>
      </li>
    </ul>
  </CockpitPanel>
</template>
