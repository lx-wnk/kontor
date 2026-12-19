<script setup lang="ts">
// shortcut: deep import until the insights folder has a barrel (INT request in the S5 report).
// eslint-disable-next-line boundary/feature-internals
import type { InsightsSummary } from '@/features/insights/insightsApi'
import { useIntervalFn } from '@vueuse/core'
import { onMounted, ref } from 'vue'
import { useTodayCost } from '@/composables/useTodayCost'
// eslint-disable-next-line boundary/feature-internals
import { fetchSummary } from '@/features/insights/insightsApi'
import { formatCost, formatTokens } from '@/utils/format'

// Matches the server's cost re-scan cadence (useTodayCost).
const REFRESH_MS = 5 * 60 * 1000

// Cost comes from the status bar's own source, so the two never disagree on one screen.
const { todayUsd, start } = useTodayCost()
const summary = ref<InsightsSummary | null>(null)
const failed = ref(false)

async function load() {
  // The server keys days in UTC, as presetRange does.
  const day = new Date().toISOString().slice(0, 10)
  try {
    // shortcut: fetchSummary ignores preset but its type requires it; drop it once the type allows (INT request in the S5 report).
    summary.value = await fetchSummary({ preset: '7d', from: day, to: day })
    failed.value = false
  }
  catch {
    failed.value = summary.value === null
  }
}

onMounted(() => {
  start()
  void load()
})
useIntervalFn(load, REFRESH_MS)
</script>

<template>
  <section data-testid="zentrale-today" class="k-card" aria-labelledby="zentrale-today-title">
    <div class="k-card__head">
      <h3 id="zentrale-today-title" class="k-card__title">
        Today
      </h3>
    </div>
    <div v-if="summary" class="k-card__body stats">
      <div>
        <div data-testid="zentrale-today-cost" class="title mono">
          {{ todayUsd === null ? '—' : formatCost(todayUsd) }}
        </div>
        <div class="small text-fg-mute">
          Cost
        </div>
      </div>
      <div>
        <div class="title mono">
          {{ formatTokens(summary.current.tokens) }}
        </div>
        <div class="small text-fg-mute">
          Tokens
        </div>
      </div>
      <div>
        <div class="title mono">
          {{ summary.current.sessions }}
        </div>
        <div class="small text-fg-mute">
          Sessions
        </div>
      </div>
    </div>
    <p v-else class="k-card__body small text-fg-mute" role="status">
      {{ failed ? 'Today\'s numbers could not be loaded.' : 'Loading today\'s numbers…' }}
    </p>
    <p v-if="summary?.previous" class="today__foot small text-fg-mute">
      {{ formatCost(summary.previous.costUsd) }} yesterday
    </p>
  </section>
</template>

<style scoped>
.stats { display: grid; grid-template-columns: repeat(auto-fit, minmax(104px, 1fr)); gap: var(--space-16); }
.today__foot { padding: 0 var(--space-16) var(--space-16); }
</style>
