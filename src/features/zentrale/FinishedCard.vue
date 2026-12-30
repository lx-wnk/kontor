<script setup lang="ts">
import { computed, inject } from 'vue'
import { FINISHED, OPEN_TASK } from '@/composables/openTask'
import { markSeen, NextThingCard } from '@/features/mission'

const finished = inject(FINISHED, computed(() => []))
const openTask = inject(OPEN_TASK, () => {})
</script>

<template>
  <section v-if="finished.length" data-testid="zentrale-finished" class="k-card" aria-labelledby="zentrale-finished-title">
    <div class="k-card__head">
      <h3 id="zentrale-finished-title" class="k-card__title">
        Finished
      </h3>
      <span data-testid="zentrale-finished-count" class="k-count">{{ finished.length }}</span>
    </div>
    <ul class="finished">
      <li v-for="(t, i) in finished" :key="t.key" :data-key="t.key" class="finished__item">
        <NextThingCard :next="t" :position="i" variant="row" @open="openTask" @put-away="markSeen(t.key, t.since, $event)" />
      </li>
    </ul>
  </section>
</template>

<style scoped>
.finished { list-style: none; margin: 0; padding: var(--space-8) var(--space-16); max-height: 45vh; overflow-y: auto; }
.finished__item { padding: var(--space-16) 0; border-top: 1px solid var(--line); }
.finished__item:first-child { border-top: 0; }
</style>
