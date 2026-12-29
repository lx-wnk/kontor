<script setup lang="ts">
import { computed, inject } from 'vue'
import { useKontorDock } from '@/composables/kontorDock'
import { NEEDS_YOU, NEEDS_YOU_LOAD } from '@/composables/openTask'
import { useAgents } from '@/features/agents'
import { NeedsYouQueue } from '@/features/mission'
import CalendarCard from './CalendarCard.vue'
import FinishedCard from './FinishedCard.vue'
import GitHubCard from './GitHubCard.vue'
import KnowHowCard from './KnowHowCard.vue'
import LiveWorkCard from './LiveWorkCard.vue'
import TodayCard from './TodayCard.vue'
import { heroHeadline, heroSummary, liveStatus } from './zentrale'
import ZentraleComposer from './ZentraleComposer.vue'
import './zentrale.css'

const needsYou = inject(NEEDS_YOU, computed(() => []))
const load = inject(NEEDS_YOU_LOAD)
const state = computed(() => load?.state.value ?? 'loading')
const { agents } = useAgents({ autoStart: false })
const dock = useKontorDock()

const working = computed(() => agents.value.filter(a => liveStatus(a).tone === 'working').length)
</script>

<template>
  <section data-testid="zentrale-view" class="zentrale" :class="{ 'zentrale--dock': dock.open.value }" aria-labelledby="zentrale-view-title">
    <div class="zentrale__hero">
      <h2 id="zentrale-view-title" data-testid="zentrale-hero" class="display">
        {{ heroHeadline(needsYou.length, state) }}
      </h2>
      <p data-testid="zentrale-summary" class="body text-fg-soft">
        {{ heroSummary(needsYou, working, state) }}
      </p>
    </div>
    <ZentraleComposer />
    <div class="zentrale__grid">
      <div class="zentrale__col">
        <NeedsYouQueue variant="card" />
        <FinishedCard />
        <LiveWorkCard />
      </div>
      <div class="zentrale__col">
        <CalendarCard />
        <TodayCard />
        <KnowHowCard />
        <GitHubCard />
      </div>
    </div>
  </section>
</template>

<style scoped>
.zentrale { display: flex; flex-direction: column; gap: var(--space-24); width: 100%; max-width: 1200px; margin-inline: auto; }
.zentrale__hero { display: flex; flex-direction: column; gap: var(--space-8); }
.zentrale__grid { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: var(--space-24); align-items: start; }
.zentrale__col { display: flex; flex-direction: column; gap: var(--space-24); min-width: 0; }
/* Spec C: one column below 1180px, or below 1640px while the 400px dock takes its share. */
@media (max-width: 1180px) {
  .zentrale__grid { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 1640px) {
  .zentrale--dock .zentrale__grid { grid-template-columns: minmax(0, 1fr); }
}
</style>
