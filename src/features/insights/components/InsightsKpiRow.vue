<script setup lang="ts">
import type { InsightsSummary, InsightsTotals } from '../insightsApi'
import { computed } from 'vue'
import AppCard from '@/components/ui/AppCard.vue'
import { formatCost, formatTokens, formatUptime } from '@/utils/format'
import { estimateMark } from '../estimateMark'

const props = defineProps<{ summary: InsightsSummary | null }>()

type Metric = 'costUsd' | 'agentMs' | 'tokens' | 'sessions'

const legacyCount = computed(() => (props.summary?.current.legacy ?? 0) + (props.summary?.previous?.legacy ?? 0))
const SKEWED_BY_LEGACY: Metric[] = ['tokens', 'agentMs']

function delta(metric: Metric): string {
  if (legacyCount.value > 0 && SKEWED_BY_LEGACY.includes(metric))
    return ''
  const prev: InsightsTotals | null | undefined = props.summary?.previous
  if (!prev || !prev[metric])
    return ''
  const pct = Math.round(((props.summary!.current[metric] - prev[metric]) / prev[metric]) * 100)
  return `${pct >= 0 ? '▲' : '▼'}${Math.abs(pct)}%`
}

const mark = computed(() => estimateMark((props.summary?.current.estimated ?? 0) > 0 ? 'estimate' : ''))
const costMark = computed(() => (props.summary?.current.unknownCost ?? 0) > 0 ? estimateMark('', true) : mark.value)
const NO_MARK = estimateMark('')

const tiles = computed(() => {
  const c = props.summary?.current
  return [
    { key: 'cost', label: 'Cost', metric: 'costUsd' as const, mark: costMark.value, value: c ? formatCost(c.costUsd, c.unknownCost > 0) : '—' },
    { key: 'agent', label: 'Agent time', metric: 'agentMs' as const, mark: mark.value, value: c ? formatUptime(Math.floor(c.agentMs / 1000)) : '—' },
    { key: 'tokens', label: 'Tokens', metric: 'tokens' as const, mark: NO_MARK, value: c ? formatTokens(c.tokens) : '—' },
    { key: 'sessions', label: 'Sessions', metric: 'sessions' as const, mark: NO_MARK, value: c ? String(c.sessions) : '—' },
  ]
})
</script>

<template>
  <div>
    <div class="grid grid-cols-2 md:grid-cols-4 gap-4">
      <AppCard v-for="t in tiles" :key="t.key" :data-testid="`kpi-${t.key}`" class="p-4 flex flex-col gap-1">
        <div class="small soft">
          {{ t.label }}
        </div>
        <div class="display k-mono" :title="t.mark.title || undefined">
          {{ t.mark.prefix }}<span v-if="t.mark.srLabel" class="sr-only">{{ t.mark.srLabel }}</span>{{ t.value }}
        </div>
        <div v-if="delta(t.metric)" class="small muted k-mono">
          {{ delta(t.metric) }} vs previous period
        </div>
      </AppCard>
    </div>
    <p v-if="summary && summary.current.estimated > 0" class="mt-2 text-xs text-fg-mute">
      {{ summary.current.estimated }} of {{ summary.current.sessions }} sessions estimated
    </p>
    <p v-if="summary && summary.current.unknownCost > 0" data-testid="kpi-unknown-cost" class="mt-1 text-xs text-fg-mute">
      {{ summary.current.unknownCost }} {{ summary.current.unknownCost === 1 ? 'session' : 'sessions' }} used a model without a known price, so the cost is incomplete
    </p>
    <p v-if="legacyCount > 0" class="mt-1 text-xs text-fg-mute">
      {{ legacyCount }} {{ legacyCount === 1 ? 'session' : 'sessions' }} recorded before per-session tracking
    </p>
  </div>
</template>
