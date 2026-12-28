<script setup lang="ts">
import type { CostSummary, WeekPoint } from '../composables/useCostAnalytics'
import { computed } from 'vue'
import { COST_UNKNOWN_TITLE, formatCost } from '@/utils/format'

const props = defineProps<{ summary: CostSummary }>()

const DAY_MS = 86_400_000

/** The days of a week that the period covers: its first and its current week can be cut. */
function weekLabel(start: string): string {
  const { from, to } = props.summary
  // UTC on both sides: plain dates, so no clock change can shift one.
  const first = Math.max(Date.parse(start), Date.parse(from))
  const last = Math.min(Date.parse(start) + 6 * DAY_MS, Date.parse(to))
  const year = start.slice(0, 4) === to.slice(0, 4) ? undefined : 'numeric'
  return new Intl.DateTimeFormat(undefined, { year, month: 'short', day: 'numeric', timeZone: 'UTC' }).formatRange(first, last)
}

const weeks = computed(() => [...props.summary.byWeek].reverse().map(w => ({ ...w, label: weekLabel(w.start) })))

const rows = computed(() => props.summary.byProject.map((p) => {
  const used = new Map(p.byWeek.map(w => [w.start, w]))
  return { ...p, cells: weeks.value.map((w): Pick<WeekPoint, 'costUsd' | 'costUnknown'> => used.get(w.start) ?? { costUsd: 0, costUnknown: false }) }
}))
</script>

<template>
  <!-- Focusable, because a long period scrolls sideways and nothing in the table takes the focus. -->
  <div class="overflow-x-auto focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:outline-none" role="region" aria-label="Spend by project and week" tabindex="0">
    <table class="w-full text-xs text-right font-mono tabular-nums whitespace-nowrap">
      <thead class="text-fg-mute">
        <tr class="border-b border-line">
          <th scope="col" class="sticky left-0 bg-card py-2 pr-3 text-left font-medium">
            Project
          </th>
          <th scope="col" class="py-2 px-3 font-medium">
            Total
          </th>
          <th v-for="w in weeks" :key="w.start" scope="col" class="py-2 px-3 font-medium" :title="w.week">
            {{ w.label }}
          </th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="p in rows" :key="p.projectPath" class="border-b border-line">
          <th scope="row" class="sticky left-0 bg-card max-w-28 truncate sm:max-w-40 py-2 pr-3 text-left font-normal text-fg-soft" :title="p.projectPath">
            {{ p.projectName }}
          </th>
          <td class="py-2 px-3 text-success-text" :title="p.costUnknown ? COST_UNKNOWN_TITLE : undefined">
            {{ formatCost(p.costUsd, p.costUnknown) }}
          </td>
          <td v-for="(c, i) in p.cells" :key="weeks[i].start" class="py-2 px-3" :class="c.costUsd || c.costUnknown ? 'text-fg' : 'text-fg-mute'" :title="c.costUnknown ? COST_UNKNOWN_TITLE : undefined">
            {{ formatCost(c.costUsd, c.costUnknown) }}
          </td>
        </tr>
      </tbody>
      <tfoot v-if="rows.length > 1">
        <tr>
          <th scope="row" class="sticky left-0 bg-card py-2 pr-3 text-left font-medium text-fg">
            All projects
          </th>
          <td class="py-2 px-3 text-success-text" :title="summary.costUnknown ? COST_UNKNOWN_TITLE : undefined">
            {{ formatCost(summary.totalUsd, summary.costUnknown) }}
          </td>
          <td v-for="w in weeks" :key="w.start" class="py-2 px-3 text-fg" :title="w.costUnknown ? COST_UNKNOWN_TITLE : undefined">
            {{ formatCost(w.costUsd, w.costUnknown) }}
          </td>
        </tr>
      </tfoot>
    </table>
  </div>
</template>
