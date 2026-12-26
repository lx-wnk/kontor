<script setup lang="ts">
import type { NextKind } from '../composables/useNextThing'
import { computed, inject, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { NEEDS_YOU, NEEDS_YOU_FOCUS, NEEDS_YOU_LOAD, NEEDS_YOU_QUEUES, NEEDS_YOU_UNKNOWN, OPEN_TASK, PENDING_PERMISSIONS } from '@/composables/openTask'
import { markSeen } from '../composables/useAttentionMarks'
import NextThing from './NextThing.vue'

const props = defineProps<{ variant: 'docked' | 'strip' | 'card', kinds?: readonly NextKind[] }>()

// App.vue ranks once per tick, owns navigation, and provides both to every queue via inject.
const needsYou = inject(NEEDS_YOU)
const openTask = inject(OPEN_TASK)
const focusedKey = inject(NEEDS_YOU_FOCUS)
const queueCount = inject(NEEDS_YOU_QUEUES)
const load = inject(NEEDS_YOU_LOAD)
if (!needsYou || !openTask || !focusedKey || !queueCount || !load)
  throw new Error('NeedsYouQueue requires NEEDS_YOU, NEEDS_YOU_FOCUS, NEEDS_YOU_QUEUES, NEEDS_YOU_LOAD and OPEN_TASK from App.vue')
onMounted(() => {
  queueCount.value++
})
onUnmounted(() => {
  queueCount.value--
})
// App.vue provides the one usePendingPermissions(tasks) instance — a local
// call here would open a second, out-of-sync cache.
const pendingPermissions = inject(PENDING_PERMISSIONS)
if (!pendingPermissions)
  throw new Error('NeedsYouQueue requires PENDING_PERMISSIONS to be provided by App.vue')
const { refresh } = pendingPermissions

const ranked = computed(() => props.kinds ? needsYou.value.filter(t => props.kinds!.includes(t.kind)) : needsYou.value)
// A failed load is worth a word next to a list too: the list may miss something.
const unknown = computed(() => {
  const state = load.state.value
  return state === 'failed' || (state === 'loading' && !ranked.value.length) ? NEEDS_YOU_UNKNOWN[state] : null
})

const root = ref<HTMLElement | null>(null)
watch(focusedKey, async (key) => {
  if (!key)
    return
  await nextTick()
  Array.from(root.value?.querySelectorAll<HTMLElement>('[data-key]') ?? []).find(el => el.dataset.key === key)?.scrollIntoView({ block: 'nearest' })
})
</script>

<template>
  <!-- card: the Zentrale's compact list, one row per item with its actions inline. -->
  <section
    v-if="variant === 'card'"
    ref="root"
    data-testid="needs-you"
    data-variant="card"
    aria-labelledby="needs-you-title"
    class="k-card k-card--signal"
  >
    <div class="k-card__head">
      <h3 id="needs-you-title" class="k-card__title">
        Needs you
      </h3>
      <span v-if="ranked.length" data-testid="needs-you-count" class="k-count k-count--signal">{{ ranked.length }}</span>
    </div>
    <ul v-if="ranked.length" class="needs">
      <li v-for="(t, i) in ranked" :key="t.key" :data-key="t.key" :aria-current="t.key === focusedKey ? 'true' : undefined" class="needs__item" :class="{ 'needs__item--focus': t.key === focusedKey }">
        <NextThing :next="t" :position="i" variant="row" @resolved="refresh" @open="openTask" @put-away="markSeen(t.key, t.since)" />
      </li>
    </ul>
    <div v-if="unknown" data-testid="needs-you-unknown" class="k-card__body body text-fg-soft flex flex-wrap items-center gap-3">
      {{ unknown }}
      <button v-if="load.state.value === 'failed'" type="button" class="k-btn k-btn--secondary k-btn--sm" data-testid="needs-you-retry" @click="load.retry()">
        Try again
      </button>
    </div>
    <p v-else-if="!ranked.length" data-testid="needs-you-empty" class="k-card__body body text-fg-soft">
      Nothing is waiting for you. Start an agent with New agent or in any terminal.
    </p>
  </section>
  <section
    v-else-if="variant === 'docked' || ranked.length > 0"
    ref="root"
    data-testid="needs-you"
    :data-variant="variant"
    aria-label="Needs you"
    :role="variant === 'strip' ? 'status' : undefined"
    :aria-live="variant === 'strip' ? 'polite' : undefined"
    :class="variant === 'strip' ? 'rounded-xl border border-warning-line bg-warning-soft px-4 py-3' : ''"
  >
    <template v-if="ranked.length > 0">
      <h2 class="mb-2 text-[0.6875rem] uppercase tracking-widest text-warning-text">
        Needs you · <span data-testid="needs-you-count">{{ ranked.length }}</span>
      </h2>
      <!-- The strip sits above the page's own content, so a long list scrolls inside it. -->
      <ul class="flex flex-col gap-3" :class="variant === 'strip' ? 'max-h-[45vh] overflow-y-auto p-0.5' : ''">
        <li v-for="(t, i) in ranked" :key="t.key" :data-key="t.key" :aria-current="t.key === focusedKey ? 'true' : undefined" class="flex flex-col gap-2 rounded-lg" :class="t.key === focusedKey ? 'ring-2 ring-accent' : ''">
          <!-- strip: the compact row, as on the Zentrale card; the hub dock keeps the full card. -->
          <NextThing :next="t" :position="i" :variant="variant === 'strip' ? 'row' : undefined" @resolved="refresh" @open="openTask" @put-away="markSeen(t.key, t.since)" />
        </li>
      </ul>
    </template>
    <div v-if="unknown" data-testid="needs-you-unknown" class="mt-2 flex flex-wrap items-center gap-3 text-[0.78125rem] text-fg-mute">
      {{ unknown }}
      <button v-if="load.state.value === 'failed'" type="button" class="k-btn k-btn--secondary k-btn--sm" data-testid="needs-you-retry" @click="load.retry()">
        Try again
      </button>
    </div>
    <!-- The dock leaves out finished agents, so an empty dock alone is no all clear. -->
    <p v-else-if="!ranked.length && needsYou.length" data-testid="needs-you-elsewhere" class="text-[0.78125rem] text-fg-mute">
      Only finished agents wait. The Zentrale lists them.
    </p>
    <NextThing v-else-if="!ranked.length" :next="null" />
  </section>
</template>

<style scoped>
.needs { list-style: none; margin: 0; padding: var(--space-8) var(--space-16); }
.needs__item { padding: var(--space-16) 0; border-top: 1px solid var(--line); border-radius: var(--radius-md); }
.needs__item:first-child { border-top: 0; }
.needs__item--focus { outline: 2px solid var(--focus); outline-offset: 2px; }
</style>
