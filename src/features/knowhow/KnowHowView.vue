<script setup lang="ts">
import { useLocalStorage } from '@vueuse/core'
import { computed, defineAsyncComponent, inject, onMounted, ref, watch } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { noteFocusPath } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { onPrimary } from '@/composables/primaryAction'
import { useProjects } from '@/composables/useProjects'
import { useObsidianGraph } from '@/features/hub'
import { agentCount, filterNotes, folderChips } from './knowhow'
import KnowHowList from './KnowHowList.vue'
import { searchNotes, useNoteRefs } from './noteRefs'
import { useTextSearch } from './useTextSearch'

const KnowHowNote = defineAsyncComponent(() => import('./KnowHowNote.vue'))
const ProjectKnowledge = defineAsyncComponent(() => import('./ProjectKnowledge.vue'))

const { status, message, notes, refresh } = useObsidianGraph()
const { byPath } = useNoteRefs()
const openSettings = inject(OPEN_SETTINGS, () => {})
const dock = useKontorDock()

// The vault, or the documents of one project.
const VAULT = 'vault'
const { projects } = useProjects()
const chosenSource = useLocalStorage('knowhow-source', '')
const source = computed(() => {
  if (chosenSource.value === VAULT || projects.value.some(p => p.id === chosenSource.value))
    return chosenSource.value
  return status.value === 'unconfigured' && projects.value.length ? projects.value[0].id : VAULT
})
const sourceOptions = computed(() => [
  { value: VAULT, label: 'Obsidian vault' },
  ...projects.value.map(p => ({ value: p.id, label: p.name })),
])

const folder = ref<string | null>(null)
const query = ref('')
const selectedPath = ref<string | null>(null)

const { hits, searching } = useTextSearch(query, async text => (await searchNotes(text)).map(h => [h.path, h.snippet]))

const chips = computed(() => folderChips(notes.value))
const list = computed(() => filterNotes(notes.value, folder.value, query.value, hits.value?.snippets))
const selected = computed(() => notes.value.find(n => n.path === selectedPath.value) ?? list.value[0] ?? null)

function select(path: string): void {
  selectedPath.value = path
}

// Another page asked for a note: show it once the graph has it, even if the filters hid it.
watch([noteFocusPath, notes], ([path, all]) => {
  if (!path || !all.length)
    return
  noteFocusPath.value = null
  chosenSource.value = VAULT
  if (!all.some(n => n.path === path))
    return
  folder.value = null
  query.value = ''
  selectedPath.value = path
}, { immediate: true })

onPrimary('knowhow', () => {
  dock.prefill('Write a new note in the vault about ')
  dock.show()
})

onMounted(() => void refresh())

function agentsLabel(path: string): string {
  const n = agentCount(byPath.value.get(path))
  return `${n} ${n === 1 ? 'agent' : 'agents'}`
}
</script>

<template>
  <section data-testid="knowhow-view" class="kh" :class="{ 'kh--sources': projects.length }" aria-label="Know-how">
    <div v-if="projects.length" class="kh-source">
      <label for="knowhow-source" class="k-field__label">Source</label>
      <AppSelect id="knowhow-source" :model-value="source" :options="sourceOptions" class="kh-select" @update:model-value="chosenSource = $event" />
    </div>
    <ProjectKnowledge v-if="source !== VAULT" :key="source" :project-id="source" />
    <div v-else-if="status === 'unconfigured'" class="k-notice k-notice--info kh-notice" data-testid="knowhow-unconfigured">
      <AppIcon name="book" />
      <span class="kh-grow">Connect your Obsidian vault to see its notes and which agents read or wrote them.</span>
      <button type="button" class="k-btn k-btn--secondary k-btn--sm" data-testid="knowhow-configure" @click="openSettings('obsidian')">
        Configure Obsidian
      </button>
    </div>
    <div v-else-if="status === 'denied' || status === 'failed'" class="k-notice k-notice--danger kh-notice" role="alert" data-testid="knowhow-error">
      <span class="kh-grow">The vault could not be read: {{ message }}</span>
      <button type="button" class="k-btn k-btn--secondary k-btn--sm" @click="refresh(true)">
        Retry
      </button>
    </div>
    <template v-else>
      <div class="kh__side">
        <div class="kh-chips" role="group" aria-label="Filter notes">
          <button
            v-for="chip in chips"
            :key="chip.id ?? ''"
            type="button"
            class="k-chip"
            data-testid="knowhow-folder"
            :aria-pressed="folder === chip.id"
            @click="folder = chip.id"
          >
            <AppIcon :name="chip.id === null ? 'book' : 'folder'" />{{ chip.label }}<span class="k-count">{{ chip.count }}</span>
          </button>
        </div>
        <KnowHowList
          v-model:query="query"
          :items="list"
          :snippets="hits?.snippets"
          :searching="searching"
          :failed="hits?.failed"
          :selected-path="selected?.path"
          label="Search notes"
          :empty-text="status === 'ready' ? 'No note matches. Ask the Kontor session to write one.' : 'Loading notes…'"
          @select="select"
        >
          <template #aside="{ item }">
            <span class="small">{{ agentsLabel(item.path) }}</span>
          </template>
        </KnowHowList>
      </div>
      <KnowHowNote
        v-if="selected"
        :key="selected.path"
        :note="selected"
        :notes="notes"
        :refs="byPath.get(selected.path) ?? []"
        @open-note="select"
      />
    </template>
  </section>
</template>

<style>
/* Unscoped, under .kh: KnowHowList, KnowHowNote and ProjectKnowledge share these rules. */
.kh { display: grid; grid-template-columns: 380px minmax(0, 1fr); flex: 1 1 0; height: 0; min-height: 0; gap: var(--space-16); }
.kh--sources { grid-template-rows: auto minmax(0, 1fr); }
.kh-source { grid-column: 1 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-8); }
.kh .kh-select { width: 220px; max-width: 100%; }
.kh-notice { grid-column: 1 / -1; align-self: start; }
.kh__side { display: flex; flex-direction: column; gap: var(--space-16); min-height: 0; min-width: 0; }
.kh__scroll { flex: 1; min-height: 0; overflow: auto; }
.kh .kh-pad { padding: var(--space-8); }
.kh .kh-chips { display: flex; flex-wrap: wrap; gap: var(--space-8); }
.kh .kh-rows { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
.kh .kh-rows .k-row { position: relative; }
.kh .kh-rows .k-row.kh-current { background: var(--surface-3); }
.kh .kh-rows .k-row__aside { position: relative; z-index: 1; justify-content: flex-end; }
.kh .kh-rows .k-row__meta { flex-wrap: nowrap; min-width: 0; }
.kh .kh-ic { display: grid; place-items: center; height: 20px; align-self: start; color: var(--ink-mute); }
.kh .kh-empty { padding: var(--space-16); color: var(--ink-soft); }
.kh .kh-grow { flex: 1; min-width: 0; }
.kh .kh-min0 { min-width: 0; }
.kh .kh-trunc { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kh .kh-snippet { margin: var(--space-4) 0 0; font-size: 0.75rem; line-height: 1rem; color: var(--ink-soft); overflow-wrap: anywhere; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; overflow: hidden; }
.kh .row-open { display: block; max-width: 100%; padding: 0; border: 0; background: none; font: inherit; color: inherit; text-align: left; cursor: pointer; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.kh .row-open::after { content: ""; position: absolute; inset: 0; border-radius: var(--radius-md); }
.kh .row-open:focus-visible { outline: none; }
.kh .row-open:focus-visible::after { outline: 2px solid var(--focus); outline-offset: -2px; }
.kh .kh-note { display: flex; flex-direction: column; gap: var(--space-16); min-height: 0; min-width: 0; overflow: auto; padding: var(--space-24) var(--space-32); background: var(--surface-1); border: 1px solid var(--line); border-radius: var(--radius-lg); }
.kh .kh-note > * { max-width: 760px; }
.kh .kh-note__meta { display: flex; align-items: center; gap: var(--space-8); color: var(--ink-mute); }
.kh .kh-note__actions { display: flex; flex-wrap: wrap; gap: var(--space-8); }
.kh .kh-note__status:empty { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
.kh .kh-note__status { color: var(--danger); }
.kh .kh-note__body { color: var(--ink); }
.kh .kh-note__body ul { list-style: disc; }
.kh .kh-note__body ol { list-style: decimal; }
.kh .kh-note__body h1, .kh .kh-note__body h2, .kh .kh-note__body h3 { margin: var(--space-8) 0 var(--space-4); }
.kh .kh-note__error { color: var(--danger); }
.kh .kh-note__soft { color: var(--ink-mute); }
.kh .kh-note__stack { display: flex; flex-direction: column; gap: var(--space-8); }
.kh-note > .title { margin: 0; }
@media (max-width: 900px) {
  .kh .kh-note { padding: var(--space-16); }
}
@media (max-width: 900px) {
  .kh { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); }
  .kh--sources { grid-template-rows: auto auto minmax(0, 1fr); }
  .kh__scroll { max-height: 220px; flex: none; }
}
</style>
