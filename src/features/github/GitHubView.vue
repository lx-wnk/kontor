<script setup lang="ts">
import type { GHSort, GitHubFilter } from './githubModel'
import { computed, inject, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { useSettings } from '@/features/settings'
import { errorMessage } from '@/utils/errorMessage'
import { addExclude, excludeEntries, filterCounts, GH_FILTERS, GH_SORT_OPTIONS, groupByRepo, matchesFilter, sortItems } from './githubModel'
import GitHubRow from './GitHubRow.vue'
import { useGitHubInbox } from './useGitHubInbox'

const LS_SORT = 'github.sort'
const LS_GROUPED = 'github.grouped'
const KEY_EXCLUDE = 'github.exclude'
const UNDO_MS = 8000

function loadSort(): GHSort {
  const v = localStorage.getItem(LS_SORT)
  return GH_SORT_OPTIONS.some(o => o.value === v) ? v as GHSort : 'updated-desc'
}
function loadGrouped(): boolean {
  return localStorage.getItem(LS_GROUPED) === 'true'
}

let undoTimer: ReturnType<typeof setTimeout> | undefined
const openSettings = inject(OPEN_SETTINGS, undefined)
const inbox = useGitHubInbox()
const settings = useSettings()

const filter = ref<GitHubFilter>('review')
const sortOrder = ref<GHSort>(loadSort())
const grouped = ref(loadGrouped())

watch(sortOrder, v => localStorage.setItem(LS_SORT, v))
watch(grouped, v => localStorage.setItem(LS_GROUPED, String(v)))

const counts = computed(() => filterCounts(inbox.items.value))
const sorted = computed(() => sortItems(inbox.items.value, sortOrder.value))
const shown = computed(() => sorted.value.filter(i => matchesFilter(i, filter.value)))
const shownGroups = computed(() => grouped.value ? groupByRepo(shown.value) : null)
const excluded = computed(() => excludeEntries(settings.items.value.find(s => s.key === KEY_EXCLUDE)?.value ?? '').length)

// What "fresh" means is fixed when the page opens; leaving it is the visit.
const seenAtOnEntry = ref(inbox.seenAt.value ?? Date.now())
function isFreshRow(updatedAt: string) {
  return Date.parse(updatedAt) > seenAtOnEntry.value
}

onMounted(() => {
  void settings.refetch()
  void inbox.fetchSummary()
})
onBeforeUnmount(() => {
  inbox.markSeen()
  clearTimeout(undoTimer)
})

// A stack, so a second exclude never drops the first one's Undo: each entry
// holds the stored value from before its own write.
const undos = ref<{ repo: string, previous: string, hidden: number }[]>([])
const undo = computed(() => undos.value.at(-1) ?? null)
const actionError = ref('')

async function exclude(repo: string) {
  actionError.value = ''
  try {
    // Read the stored value right before writing, so Undo restores it exactly.
    await settings.refetch()
    const previous = settings.items.value.find(s => s.key === KEY_EXCLUDE)?.value ?? ''
    const before = inbox.items.value.length
    await settings.update(KEY_EXCLUDE, addExclude(previous, repo))
    await inbox.fetchSummary({ afterWrite: true })
    undos.value.push({ repo, previous, hidden: Math.max(0, before - inbox.items.value.length) })
    clearTimeout(undoTimer)
    undoTimer = setTimeout(() => (undos.value = []), UNDO_MS)
  }
  catch (e) {
    actionError.value = errorMessage(e, `Could not exclude ${repo}`)
  }
}

async function undoExclude() {
  const u = undo.value
  if (!u)
    return
  try {
    await settings.update(KEY_EXCLUDE, u.previous)
    undos.value.pop()
    clearTimeout(undoTimer)
    if (undos.value.length)
      undoTimer = setTimeout(() => (undos.value = []), UNDO_MS)
    await inbox.fetchSummary({ afterWrite: true })
  }
  catch (e) {
    // The entry stays, so Undo can be retried.
    actionError.value = errorMessage(e, `Could not restore ${u.repo}`)
  }
}

const notice = computed(() => {
  if (inbox.unconfigured.value)
    return 'GitHub is not connected. Add a token or sign in with the GitHub CLI in Settings.'
  return inbox.denied.value ?? inbox.error.value
})
</script>

<template>
  <section class="gh-page" data-testid="github-view" aria-labelledby="github-view-title">
    <h2 id="github-view-title" class="sr-only">
      GitHub
    </h2>
    <div class="gh-head" data-testid="github-head">
      <p class="body soft grow">
        Tracking every repository you are involved in ·
        <span class="mono" data-testid="github-tracked">{{ inbox.repos.value.length }}</span> repositories ·
        <span class="mono" data-testid="github-excluded">{{ excluded }}</span> excluded
      </p>
      <button type="button" class="k-btn k-btn--ghost k-btn--sm" data-testid="github-manage" @click="openSettings?.('github')">
        Manage
      </button>
      <button type="button" class="k-btn k-btn--secondary" data-testid="github-refresh" :disabled="inbox.loading.value" @click="inbox.fetchSummary({ refresh: true })">
        {{ inbox.loading.value ? 'Refreshing…' : 'Refresh' }}
      </button>
    </div>

    <p v-if="actionError" class="k-notice k-notice--danger" role="alert" data-testid="github-action-error">
      {{ actionError }}
    </p>

    <div class="gh-chips" role="group" aria-label="Filter GitHub items">
      <button
        v-for="f in GH_FILTERS"
        :key="f.id"
        type="button"
        class="k-chip"
        :aria-pressed="filter === f.id"
        :data-testid="`github-chip-${f.id}`"
        @click="filter = f.id"
      >
        {{ f.label }}<span class="k-count" :class="{ 'k-count--signal': f.id === 'review' && counts.review > 0 }">{{ counts[f.id] }}</span>
      </button>
    </div>

    <div class="gh-controls" data-testid="github-controls">
      <AppSelect v-model="sortOrder" :options="GH_SORT_OPTIONS" aria-label="Sort" size="compact" data-testid="github-sort" />
      <button
        type="button"
        class="k-btn k-btn--ghost k-btn--sm"
        :aria-pressed="grouped"
        data-testid="github-group-toggle"
        @click="grouped = !grouped"
      >
        Group by repository
      </button>
    </div>

    <p v-if="notice" class="k-notice k-notice--info" role="status" data-testid="github-notice">
      {{ notice }}
    </p>
    <div v-else-if="inbox.loading.value && !inbox.items.value.length" class="k-card gh-empty" data-testid="github-loading">
      <p class="body soft">
        Loading…
      </p>
    </div>
    <div v-else-if="!shown.length" class="k-card gh-empty" data-testid="github-empty">
      <p class="heading">
        Nothing here
      </p>
      <p class="body soft">
        No items match this filter. Kontor checks every tracked repository again on Refresh.
      </p>
    </div>
    <div v-else class="k-card gh-list">
      <template v-if="shownGroups">
        <section v-for="g in shownGroups" :key="g.repo" class="gh-group">
          <h3 class="gh-group__heading" data-testid="github-group-heading">
            {{ g.repo }}
          </h3>
          <ul class="gh-rows">
            <GitHubRow v-for="item in g.items" :key="item.id" :item="item" :fresh="isFreshRow(item.updatedAt)" @exclude="exclude" />
          </ul>
        </section>
      </template>
      <ul v-else class="gh-rows">
        <GitHubRow v-for="item in shown" :key="item.id" :item="item" :fresh="isFreshRow(item.updatedAt)" @exclude="exclude" />
      </ul>
    </div>

    <div v-if="undo" class="gh-undo" role="status" data-testid="github-undo-bar">
      <span>Excluded {{ undo.repo }}. {{ undo.hidden }} {{ undo.hidden === 1 ? 'row' : 'rows' }} hidden.</span>
      <button type="button" class="k-btn k-btn--ghost k-btn--sm" data-testid="github-undo" @click="undoExclude">
        Undo
      </button>
    </div>
  </section>
</template>

<style scoped>
.gh-page { width: 100%; display: flex; flex-direction: column; gap: var(--space-24); max-width: 1200px; margin-inline: auto; }
.gh-head { display: flex; align-items: center; gap: var(--space-8); flex-wrap: wrap; }
.gh-chips { display: flex; flex-wrap: wrap; gap: var(--space-8); }
.gh-controls { display: flex; align-items: center; gap: var(--space-8); flex-wrap: wrap; }
.gh-list { padding: var(--space-8); }
.gh-group + .gh-group { margin-top: var(--space-16); }
.gh-group__heading { font-size: var(--text-sm); font-weight: 600; color: var(--ink-mute); padding: var(--space-4) var(--space-8); }
.gh-rows { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; }
.gh-empty { padding: var(--space-24); text-align: center; }
.gh-undo { position: fixed; bottom: var(--space-24); left: 50%; transform: translateX(-50%); z-index: 60; display: flex; align-items: center; gap: var(--space-16); padding: var(--space-8) var(--space-16); border: 1px solid var(--line-strong); border-radius: var(--radius-md); background: var(--surface-2); box-shadow: var(--shadow-overlay); }
</style>
