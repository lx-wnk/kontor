<script setup lang="ts">
import { computed } from 'vue'
import MarkdownText from '@/components/ui/MarkdownText.vue'
import { useViewState } from '@/composables/useViewState'
import { useAgents } from '@/features/agents'
import { COST_UNKNOWN_TITLE, formatCost } from '@/utils/format'
import { agentLabel, liveAgents, liveStatus } from './zentrale'

const LIVE_ROWS = 5

const { agents, selectAgent } = useAgents({ autoStart: false })
const { activeView } = useViewState()
const live = computed(() => liveAgents(agents.value, Infinity))
const rows = computed(() => live.value.slice(0, LIVE_ROWS).map(a => ({ agent: a, status: liveStatus(a) })))
</script>

<template>
  <section data-testid="zentrale-live" class="k-card" aria-labelledby="zentrale-live-title">
    <div class="k-card__head">
      <h3 id="zentrale-live-title" class="k-card__title">
        Live work
      </h3>
      <button type="button" data-testid="zentrale-live-all" class="k-btn k-btn--ghost k-btn--sm" @click="activeView = 'fleet'">
        All {{ live.length }} live <span aria-hidden="true" class="z-chevron">›</span>
      </button>
    </div>
    <ul v-if="rows.length" class="live">
      <li v-for="{ agent: a, status } in rows" :key="a.sessionId">
        <button type="button" data-testid="zentrale-live-row" class="k-row live__row" @click="selectAgent(a)">
          <span class="k-dot" :class="status.tone !== 'idle' && `k-dot--${status.tone}`" aria-hidden="true" />
          <span class="min-w-0">
            <span class="k-row__title z-line">{{ agentLabel(a) }}</span>
            <span class="k-row__meta z-line">
              <MarkdownText v-if="!a.currentAction && a.lastOutput" :text="a.lastOutput" preview />
              <template v-else>{{ a.currentAction || a.cwd }}</template>
            </span>
          </span>
          <span class="k-row__aside">
            <span class="mono-small" :title="a.costUnknown ? COST_UNKNOWN_TITLE : undefined">{{ formatCost(a.costEstimate, a.costUnknown) }}</span>
            <span class="k-pill" :class="`k-pill--${status.tone}`">{{ status.label }}</span>
          </span>
        </button>
      </li>
    </ul>
    <p v-else class="k-card__body body text-fg-soft">
      No agent runs right now.
    </p>
  </section>
</template>

<style scoped>
.live { list-style: none; margin: 0; padding: var(--space-8); }
.live__row { width: 100%; border: 0; background: transparent; font: inherit; color: inherit; text-align: left; cursor: pointer; }
</style>
