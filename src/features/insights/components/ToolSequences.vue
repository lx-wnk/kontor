<script setup lang="ts">
import { computed } from 'vue'
import { usePatterns } from '@/composables/usePatterns'

const TOP = 5
const SEPARATOR = ' → '

const { patterns, isLoading, error, refresh } = usePatterns()

const top = computed(() => [...patterns.value].sort((a, b) => b.frequency - a.frequency).slice(0, TOP))
const max = computed(() => top.value[0]?.frequency ?? 0)
</script>

<template>
  <section class="k-card" aria-labelledby="tool-seq-h" data-testid="tool-sequences">
    <div class="k-card__head">
      <h3 id="tool-seq-h" class="k-card__title">
        Top tool sequences
      </h3>
      <span class="small muted">Three-tool runs across all sessions</span>
      <button
        type="button"
        class="k-btn k-btn--ghost k-btn--sm ml-auto"
        data-testid="tool-sequences-refresh"
        :disabled="isLoading"
        @click="refresh"
      >
        Refresh
      </button>
    </div>
    <div class="p-2">
      <p v-if="error" role="alert" class="small text-danger-text px-4 py-2">
        {{ error }}
      </p>
      <p v-else-if="isLoading" class="small muted px-4 py-2">
        Loading…
      </p>
      <p v-else-if="top.length === 0" class="small muted px-4 py-2">
        No tool sequences yet. They appear once agents have run a few sessions.
      </p>
      <ul v-else class="flex flex-col list-none p-0">
        <li
          v-for="p in top"
          :key="p.tools"
          data-testid="tool-sequence"
          class="k-row !grid-cols-[minmax(0,1.6fr)_minmax(0,1fr)_auto] max-sm:!grid-cols-[minmax(0,1fr)_auto]"
        >
          <div class="flex items-center flex-wrap gap-1 text-fg-mute">
            <template v-for="(tool, i) in p.tools.split(SEPARATOR)" :key="i">
              <span v-if="i > 0" aria-hidden="true">›</span>
              <code class="mono-small px-1 rounded bg-raised text-fg">{{ tool }}</code>
            </template>
          </div>
          <div class="h-1 rounded-full bg-line overflow-hidden max-sm:hidden" aria-hidden="true">
            <i class="block h-full bg-info" :style="{ width: `${max ? (p.frequency / max) * 100 : 0}%` }" />
          </div>
          <span class="k-mono small text-right min-w-10">×{{ p.frequency }}</span>
        </li>
      </ul>
    </div>
  </section>
</template>
