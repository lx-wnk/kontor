<script setup lang="ts">
import { ref } from 'vue'
import { useKontorDock } from '@/composables/kontorDock'
import { KS_SUGGEST } from '@/features/dock'

const dock = useKontorDock()
const text = ref('')

// The dock sends what is queued here once it is open, so the reply shows where the session lives.
function ask(raw: string) {
  const t = raw.trim()
  if (!t)
    return
  dock.queue(t)
  dock.show()
}

function submit() {
  ask(text.value)
  text.value = ''
}
</script>

<template>
  <section data-testid="zentrale-composer" class="k-card" aria-labelledby="zentrale-composer-title">
    <div class="k-card__head composer__head">
      <h3 id="zentrale-composer-title" class="k-card__title">
        Kontor session
      </h3>
      <span class="small text-fg-mute truncate">Sees every agent, the pipeline, GitHub and your vault</span>
    </div>
    <div class="k-card__body composer__body">
      <div class="composer__row">
        <input
          v-model="text"
          data-testid="zentrale-composer-input"
          class="k-input"
          placeholder="Ask anything, or tell your agents what to do"
          aria-label="Message to Kontor session"
          autocomplete="off"
          @keydown.enter.prevent="submit"
        >
        <button type="button" data-testid="zentrale-composer-send" class="k-btn k-btn--secondary" @click="submit">
          Send
        </button>
      </div>
      <div class="composer__chips">
        <button v-for="s in KS_SUGGEST" :key="s" type="button" data-testid="zentrale-composer-suggestion" class="k-chip" @click="ask(s)">
          {{ s }}
        </button>
      </div>
    </div>
  </section>
</template>

<style scoped>
.composer__head { gap: var(--space-16); }
.composer__body { display: flex; flex-direction: column; gap: var(--space-8); }
.composer__row { display: flex; gap: var(--space-8); }
.composer__row .k-input { flex: 1; min-width: 0; }
.composer__chips { display: flex; flex-wrap: wrap; gap: var(--space-8); }
</style>
