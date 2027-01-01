<script setup lang="ts">
import type { Agenda } from '@/features/calendar'
import { useIntervalFn, useNow } from '@vueuse/core'
import { computed, inject, onMounted, ref } from 'vue'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { agendaView, fetchAgenda } from '@/features/calendar'
import { errorMessage } from '@/utils/errorMessage'

const REFRESH_MS = 5 * 60 * 1000

const openSettings = inject(OPEN_SETTINGS, undefined)
const agenda = ref<Agenda | null>()
const error = ref('')
const now = useNow({ interval: 30_000 })
const view = computed(() => agendaView(agenda.value?.events ?? [], now.value))
const days = computed(() => [
  { name: 'Today', rows: view.value.today, empty: 'Nothing more today.' },
  { name: 'Tomorrow', rows: view.value.tomorrow, empty: 'Nothing tomorrow.' },
])
const date = computed(() => now.value.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' }))

async function load() {
  try {
    agenda.value = await fetchAgenda()
    error.value = ''
  }
  catch (e) {
    error.value = errorMessage(e, 'Your calendar could not be loaded.')
  }
}

onMounted(load)
useIntervalFn(load, REFRESH_MS)
</script>

<template>
  <section v-if="agenda !== null" data-testid="zentrale-calendar" class="k-card" aria-labelledby="zentrale-calendar-title">
    <div class="k-card__head">
      <h3 id="zentrale-calendar-title" class="k-card__title">
        Calendar
      </h3>
      <span class="small text-fg-mute">{{ date }}</span>
    </div>
    <p v-if="error" class="k-card__body small text-danger-text" role="alert">
      {{ error }}
    </p>
    <p v-if="!agenda" v-show="!error" class="k-card__body small text-fg-mute" role="status">
      Loading your calendar…
    </p>
    <div v-else-if="!agenda.connected" class="z-empty">
      <p class="body text-fg-soft">
        Connect a calendar to see your appointments of today and tomorrow here.
      </p>
      <button v-if="openSettings" type="button" class="k-btn k-btn--secondary k-btn--sm" @click="openSettings('calendar')">
        Connect calendar
      </button>
    </div>
    <template v-else>
      <div class="agenda">
        <section v-for="d in days" :key="d.name" :aria-label="d.name" :data-testid="`zentrale-calendar-${d.name.toLowerCase()}`">
          <h4 class="agenda__day small text-fg-mute">
            {{ d.name }}
          </h4>
          <ul v-if="d.rows.length" class="agenda__list">
            <li v-for="t in d.rows" :key="t.event.id" class="agenda__item" data-testid="zentrale-calendar-event">
              <span class="agenda__when small" :class="t.now ? 'agenda__when--now' : 'text-fg-mute'">{{ t.when }}</span>
              <span class="agenda__what">
                <span class="z-line body" :title="t.event.title">{{ t.event.title }}</span>
                <span class="z-line small text-fg-mute" :title="t.details">{{ t.details }}</span>
              </span>
              <a
                v-if="t.event.joinUrl"
                class="k-btn k-btn--secondary k-btn--sm"
                :href="t.event.joinUrl"
                target="_blank"
                rel="noopener noreferrer"
                :aria-label="`Join ${t.event.title}`"
              >Join</a>
            </li>
          </ul>
          <p v-else class="agenda__item body text-fg-soft">
            {{ d.empty }}
          </p>
        </section>
      </div>
      <p v-for="p in agenda.problems" :key="p" class="agenda__foot small text-danger-text" role="alert">
        {{ p }}
      </p>
    </template>
  </section>
</template>

<style scoped>
.agenda { padding: var(--space-8) var(--space-16); max-height: 45vh; overflow-y: auto; }
.agenda__day { margin: var(--space-8) 0 0; font-weight: 600; }
.agenda__list { list-style: none; margin: 0; padding: 0; }
.agenda__item { display: flex; align-items: center; gap: var(--space-8); margin: 0; padding: var(--space-8) 0; }
.agenda__when { flex: 0 0 84px; font-variant-numeric: tabular-nums; }
.agenda__when--now { color: var(--patina); font-weight: 600; }
.agenda__what { flex: 1; min-width: 0; }
.agenda__foot { margin: 0; padding: 0 var(--space-16) var(--space-16); }
</style>
