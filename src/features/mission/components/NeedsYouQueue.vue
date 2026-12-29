<script setup lang="ts">
import type { NextKind, NextThing as NextThingItem } from '../composables/useNextThing'
import { computed, inject, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { NEEDS_YOU, NEEDS_YOU_FOCUS, NEEDS_YOU_LOAD, NEEDS_YOU_QUEUES, NEEDS_YOU_UNKNOWN, OPEN_TASK, PENDING_PERMISSIONS } from '@/composables/openTask'
import { mailboxOf } from '@/composables/usePendingMails'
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

// Several mails of one mailbox start as one line.
const openMailboxes = ref(new Set<string>())
const mailboxes = computed(() => {
  const found = new Map<string, NextThingItem[]>()
  for (const t of ranked.value) {
    if (t.mail)
      found.set(mailboxOf(t.mail), [...(found.get(mailboxOf(t.mail)) ?? []), t])
  }
  return found
})
function folded(t: NextThingItem) {
  return !!t.mail && mailboxes.value.get(mailboxOf(t.mail))!.length > 1 && !openMailboxes.value.has(mailboxOf(t.mail))
}
/** The mailbox whose line stands above t, if t is the first of several mails from it. */
function mailboxAbove(t: NextThingItem) {
  const mails = t.mail && mailboxes.value.get(mailboxOf(t.mail))!
  return mails && mails.length > 1 && mails[0] === t ? { name: mailboxOf(t.mail!), count: mails.length } : null
}
function toggleMailbox(name: string) {
  if (!openMailboxes.value.delete(name))
    openMailboxes.value.add(name)
}

const root = ref<HTMLElement | null>(null)
watch(focusedKey, async (key) => {
  if (!key)
    return
  const mail = ranked.value.find(t => t.key === key)?.mail
  if (mail)
    openMailboxes.value.add(mailboxOf(mail))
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
    <ul v-if="ranked.length" class="needs needs--card">
      <template v-for="(t, i) in ranked" :key="t.key">
        <li v-if="mailboxAbove(t)" :class="folded(t) ? 'needs__item' : 'needs__mailbox'">
          <button type="button" data-testid="needs-you-mailbox" class="mailbox" :aria-expanded="!folded(t)" @click="toggleMailbox(mailboxAbove(t)!.name)">
            <span class="mailbox__mark" aria-hidden="true" />
            <span class="body-strong">{{ mailboxAbove(t)!.count }} mails to approve</span>
            <span class="small text-fg-soft truncate">{{ mailboxAbove(t)!.name }}</span>
          </button>
        </li>
        <li v-if="!folded(t)" :data-key="t.key" :aria-current="t.key === focusedKey ? 'true' : undefined" class="needs__item" :class="{ 'needs__item--focus': t.key === focusedKey }">
          <NextThing :next="t" :position="i" variant="row" @resolved="refresh" @open="openTask" @put-away="markSeen(t.key, t.since, $event)" />
        </li>
      </template>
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
      <ul :class="variant === 'strip' ? 'needs needs--strip' : 'flex flex-col gap-3'">
        <template v-for="(t, i) in ranked" :key="t.key">
          <li v-if="mailboxAbove(t)" :class="variant === 'strip' && (folded(t) ? 'needs__item' : 'needs__mailbox')">
            <button type="button" data-testid="needs-you-mailbox" class="mailbox" :aria-expanded="!folded(t)" @click="toggleMailbox(mailboxAbove(t)!.name)">
              <span class="mailbox__mark" aria-hidden="true" />
              <span class="body-strong">{{ mailboxAbove(t)!.count }} mails to approve</span>
              <span class="small text-fg-soft truncate">{{ mailboxAbove(t)!.name }}</span>
            </button>
          </li>
          <li v-if="!folded(t)" :data-key="t.key" :aria-current="t.key === focusedKey ? 'true' : undefined" :class="[variant === 'strip' ? 'needs__item' : 'rounded-lg', t.key === focusedKey && 'needs__item--focus']">
            <!-- strip: the compact row, as on the Zentrale card; the hub dock keeps the full card. -->
            <NextThing :next="t" :position="i" :variant="variant === 'strip' ? 'row' : undefined" @resolved="refresh" @open="openTask" @put-away="markSeen(t.key, t.since, $event)" />
          </li>
        </template>
      </ul>
    </template>
    <div v-if="unknown" data-testid="needs-you-unknown" class="mt-2 flex flex-wrap items-center gap-3 text-[0.78125rem] text-fg-mute">
      {{ unknown }}
      <button v-if="load.state.value === 'failed'" type="button" class="k-btn k-btn--secondary k-btn--sm" data-testid="needs-you-retry" @click="load.retry()">
        Try again
      </button>
    </div>
    <NextThing v-else-if="!ranked.length" :next="null" />
  </section>
</template>

<style scoped>
/* One card per item; side by side where there is room. */
.needs { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(22rem, 100%), 1fr)); gap: var(--space-8); list-style: none; margin: 0; }
.needs--card { padding: var(--space-16); }
.needs--strip { max-height: 45vh; overflow-y: auto; padding: 2px; }
.needs__item { min-width: 0; padding: var(--space-16); border: 1px solid var(--line); border-radius: var(--radius-md); background: var(--surface-1); }
.needs__item:has(.need__answer), .needs__mailbox { grid-column: 1 / -1; }
.needs__item--focus { outline: 2px solid var(--focus); outline-offset: 2px; }
.mailbox { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-8); width: 100%; min-width: 0; padding: 0; border: 0; background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.mailbox__mark { flex: none; border-block: 4px solid transparent; border-inline-start: 6px solid currentcolor; }
.mailbox[aria-expanded="true"] .mailbox__mark { transform: rotate(90deg); }
</style>
