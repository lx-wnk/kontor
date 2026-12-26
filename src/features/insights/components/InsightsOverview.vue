<script setup lang="ts">
import type { InsightsFilters, InsightsSessionRow } from '../insightsApi'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import AppCard from '@/components/ui/AppCard.vue'
import ChartDataTable from '@/components/ui/ChartDataTable.vue'
import { useCostAnalytics, useEvalMetrics } from '@/features/analytics'
import { metricLabel } from '@/utils/evalMetrics'
import { formatCost } from '@/utils/format'
import { ALL_TIME_FROM, summaryDays } from '@/utils/localDay'
import { axisTicks, dayLabels } from '../chartAxis'
import { estimateMark } from '../estimateMark'
import { fetchSessions } from '../insightsApi'
import ToolSequences from './ToolSequences.vue'

const props = defineProps<{ filters: InsightsFilters, estimated: boolean }>()
const emit = defineEmits<{ open: [row: InsightsSessionRow, el: HTMLElement] }>()

const { summary, error: costError, setRange } = useCostAnalytics()
const { openAlerts, error: evalError, startAlerts } = useEvalMetrics()

const top = ref<InsightsSessionRow[]>([])
const topError = ref<string | null>(null)
let controller: AbortController | null = null

async function loadTop() {
  controller?.abort()
  const ctrl = new AbortController()
  controller = ctrl
  try {
    const page = await fetchSessions(props.filters, { sort: 'cost', order: 'desc', limit: 5, offset: 0 }, ctrl.signal)
    top.value = page.rows
    topError.value = null
  }
  catch (e) {
    if (!ctrl.signal.aborted)
      topError.value = e instanceof Error ? e.message : String(e)
  }
}

watch(() => props.filters, (f) => {
  setRange(f.from ?? ALL_TIME_FROM, f.to, f.project ?? '')
  void loadTop()
}, { immediate: true })

onMounted(startAlerts)
onUnmounted(() => controller?.abort())

const perDay = computed(() => {
  const sums = new Map<string, number>()
  for (const p of summary.value.byDay)
    sums.set(p.day, (sums.get(p.day) ?? 0) + p.costUsd)
  return summaryDays(summary.value).map(day => ({ day, costUsd: sums.get(day) ?? 0 }))
})
const axis = computed(() => axisTicks(Math.max(0, ...perDay.value.map(d => d.costUsd))))
const xLabels = computed(() => dayLabels(perDay.value.map(d => d.day)))
const rangeLabel = computed(() => perDay.value.length ? `${perDay.value[0].day} to ${perDay.value.at(-1)!.day}` : '')
const dayCost = (usd: number): string => usd ? formatCost(usd) : '$0.00'
const tableRows = computed(() => perDay.value.map(d => ({ day: d.day, cost: dayCost(d.costUsd) })))
</script>

<template>
  <div class="flex flex-col gap-4" data-testid="insights-overview">
    <AppCard class="p-4">
      <h2 class="heading mb-3">
        Open drift alerts
        <span v-if="openAlerts.length" class="ml-1.5 text-xs bg-danger text-on-danger rounded-full px-1.5 py-0.5">{{ openAlerts.length }}</span>
      </h2>
      <p v-if="evalError" role="alert" class="text-sm text-danger-text">
        {{ evalError }}
      </p>
      <p v-else-if="!openAlerts.length" class="text-sm text-fg-mute">
        No open drift alerts.
      </p>
      <ul v-else class="flex flex-col gap-1.5 text-xs">
        <li v-for="a in openAlerts" :key="a.id" class="flex gap-3 px-3 py-2 bg-raised rounded-md">
          <span class="font-semibold text-fg">{{ metricLabel(a.metricKey) }}</span>
          <span class="font-mono text-fg-mute">{{ a.spawnerId }} / {{ a.model }} / {{ a.stage }}</span>
          <span class="font-mono text-danger-text">{{ a.direction === 'up' ? '▲' : '▼' }} {{ a.baselineValue.toFixed(3) }} → {{ a.recentValue.toFixed(3) }}</span>
        </li>
      </ul>
    </AppCard>

    <AppCard class="p-4">
      <h2 class="heading mb-3">
        Top 5 sessions by cost
      </h2>
      <p v-if="topError" role="alert" class="text-sm text-danger-text">
        {{ topError }}
      </p>
      <p v-else-if="!top.length" class="text-sm text-fg-mute">
        No sessions in this period.
      </p>
      <ol v-else class="flex flex-col gap-1">
        <li v-for="row in top" :key="row.sessionId">
          <button
            type="button"
            data-testid="top-session"
            class="w-full flex justify-between gap-3 px-3 py-2 rounded-md text-left text-sm hover:bg-raised focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:outline-none"
            @click="emit('open', row, $event.currentTarget as HTMLElement)"
          >
            <span class="truncate">{{ row.title || row.sessionId }}</span>
            <span class="font-mono shrink-0" data-testid="top-session-cost" :title="estimateMark(row.costSource, row.costUnknownModel).title">{{ estimateMark(row.costSource, row.costUnknownModel).prefix }}<span v-if="estimateMark(row.costSource, row.costUnknownModel).srLabel" class="sr-only">{{ estimateMark(row.costSource, row.costUnknownModel).srLabel }}</span>{{ formatCost(row.costUsd, row.costUnknownModel) }}</span>
          </button>
        </li>
      </ol>
    </AppCard>

    <AppCard class="p-4">
      <h2 class="heading mb-3">
        <span :title="estimated ? estimateMark('estimate').title : undefined">{{ estimated ? estimateMark('estimate').prefix : '' }}<span v-if="estimated" class="sr-only">{{ estimateMark('estimate').srLabel }}</span>Cost per day</span>
      </h2>
      <p v-if="costError" role="alert" class="text-sm text-danger-text">
        {{ costError }}
      </p>
      <p v-else-if="!perDay.length" class="text-sm text-fg-mute">
        No cost data in this period.
      </p>
      <template v-else>
        <div class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2 gap-y-1" role="group" :aria-label="`Cost per day, ${rangeLabel}`" data-testid="cost-chart">
          <div class="relative h-48 min-w-12 mono-small text-fg-mute" aria-hidden="true">
            <span
              v-for="(tick, i) in axis.ticks"
              :key="tick"
              data-testid="axis-tick"
              class="absolute right-0 -translate-y-1/2"
              :style="{ top: `${(i / (axis.ticks.length - 1)) * 100}%` }"
            >${{ tick }}</span>
          </div>
          <div
            class="grid items-end gap-1 h-48 border-b border-line-strong"
            :style="{ gridTemplateColumns: `repeat(${perDay.length}, minmax(0, 1fr))`, background: `linear-gradient(var(--line) 1px, transparent 1px) 0 0 / 100% ${100 / (axis.ticks.length - 1)}%` }"
          >
            <div
              v-for="(d, i) in perDay"
              :key="d.day"
              data-testid="day-bar"
              class="w-full max-w-12 mx-auto rounded-t-sm"
              :class="[i === perDay.length - 1 ? 'bg-fg' : 'bg-info', d.costUsd > 0 && 'min-h-0.5']"
              :style="{ height: `${(d.costUsd / axis.top) * 100}%` }"
              :title="`${d.day}: ${dayCost(d.costUsd)}`"
            />
          </div>
          <div />
          <div class="grid gap-1 text-center mono-small text-fg-mute" :style="{ gridTemplateColumns: `repeat(${perDay.length}, minmax(0, 1fr))` }" aria-hidden="true">
            <span v-for="(l, i) in xLabels" :key="perDay[i].day">{{ l }}</span>
          </div>
        </div>
        <ChartDataTable
          caption="Cost per day"
          :columns="[{ key: 'day', label: 'Day' }, { key: 'cost', label: 'Cost' }]"
          :rows="tableRows"
        />
      </template>
    </AppCard>

    <ToolSequences />
  </div>
</template>
