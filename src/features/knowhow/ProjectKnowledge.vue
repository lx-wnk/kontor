<script setup lang="ts">
import type { GraphNote } from './knowhow'
import type { KnowledgeFile, ProjectKnowledge } from './projectDocs'
import { useDocumentVisibility, useEventListener, useIntervalFn } from '@vueuse/core'
import { computed, inject, ref, shallowRef, watch } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { useServerConfig } from '@/composables/useServerConfig'
import { errorMessage } from '@/utils/errorMessage'
import { formatRelativeThenDate, homeRelative } from '@/utils/format'
import { renderMarkdown } from '@/utils/markdown'
import { filterNotes, folderChips, stripFrontmatter } from './knowhow'
import KnowHowList from './KnowHowList.vue'
import { fetchKnowledgeFile, fetchProjectKnowledge, isMarkdown, KnowledgeGoneError, resolveLink, searchKnowledge, stateLabel } from './projectDocs'
import { useTextSearch } from './useTextSearch'

// The parent keys this component by project.
const props = defineProps<{ projectId: string }>()
const openSettings = inject(OPEN_SETTINGS, () => {})
const { homedir } = useServerConfig()

const REFRESH_MS = 30_000
const HAS_SCHEME_RE = /^[a-z][a-z\d+.-]*:/i

const folder = ref('')
const state = ref('')
const place = computed(() => ({ projectId: props.projectId, folder: folder.value, state: state.value }))
const data = shallowRef<ProjectKnowledge | null>(null)
const error = ref('')
const notice = ref('')
const loading = ref(true)

// Only the latest answer counts: an older one may be of another branch.
let latestLoad = 0
async function load(): Promise<void> {
  const run = ++latestLoad
  const asked = place.value
  try {
    const answer = await fetchProjectKnowledge(asked)
    if (run !== latestLoad)
      return
    data.value = answer
    error.value = ''
  }
  catch (e) {
    if (run !== latestLoad)
      return
    if (e instanceof KnowledgeGoneError && asked.state) {
      const gone = data.value?.states.find(s => s.id === asked.state)
      notice.value = `${gone?.branch || 'The branch'} is not there any more. This is the project folder.`
      state.value = ''
      return
    }
    error.value = errorMessage(e)
  }
}
watch(place, () => {
  data.value = data.value && { ...data.value, files: [] }
  loading.value = true
  void load().finally(() => loading.value = false)
})
void load().finally(() => loading.value = false)

const visibility = useDocumentVisibility()
useIntervalFn(() => visibility.value === 'visible' && void load(), REFRESH_MS)
useEventListener(window, 'focus', () => void load())

const folderOptions = computed(() => (data.value?.folders ?? []).map(f => ({ value: f.id, label: f.label || homeRelative(f.path, homedir.value) })))
const stateOptions = computed(() => (data.value?.states ?? []).map(s => ({ value: s.id, label: stateLabel(s) })))

function pickFolder(id: string) {
  notice.value = ''
  folder.value = id
  state.value = ''
}
function pickState(id: string) {
  notice.value = ''
  state.value = id
}

type Doc = GraphNote & { file: KnowledgeFile }
const docs = computed<Doc[]>(() => (data.value?.files ?? []).map(file => ({
  file,
  path: file.path,
  title: file.path.slice(file.path.lastIndexOf('/') + 1),
  mtimeMs: file.modifiedMs ?? 0,
  links: [],
  backlinks: [],
})))

const top = ref<string | null>(null)
const query = ref('')
// What the list shows, as one value: the search runs again when a document changed.
const listVersion = computed(() => `${folder.value}|${state.value}|${docs.value.map(d => d.file.version).join()}`)
// The query whose result the server had to cut.
const cutQuery = ref('')
const { hits, searching } = useTextSearch(query, async (text) => {
  const found = await searchKnowledge(place.value, text)
  if (text === query.value.trim())
    cutQuery.value = found.truncated ? text : ''
  return found.hits.map(h => [h.path, h.snippet])
}, listVersion)
const chips = computed(() => folderChips(docs.value, 'All documents'))
const activeTop = computed(() => chips.value.some(c => c.id === top.value) ? top.value : null)
const list = computed(() => filterNotes(docs.value, activeTop.value, query.value, hits.value?.snippets))

const selectedPath = ref('')
const selected = computed(() => docs.value.find(d => d.path === selectedPath.value) ?? list.value[0] ?? null)

const body = ref('')
const bodyError = ref('')
const linkNotice = ref('')
let latestRead = 0
watch(() => selected.value && [props.projectId, folder.value, state.value, selected.value.path, selected.value.file.version].join('\n'), async (key, before) => {
  const run = ++latestRead
  linkNotice.value = ''
  const doc = selected.value
  if (!key || !doc)
    return
  // A newer version replaces the text in place; another document must not show the old one.
  if (before?.split('\n')[3] !== doc.path)
    body.value = ''
  bodyError.value = ''
  try {
    const text = await fetchKnowledgeFile(place.value, doc.path)
    if (run === latestRead)
      body.value = text
  }
  catch (e) {
    if (run === latestRead)
      bodyError.value = errorMessage(e)
  }
}, { immediate: true })
const html = computed(() => selected.value && isMarkdown(selected.value.path) ? renderMarkdown(stripFrontmatter(body.value)) : '')

// A relative link names another document; followed by the browser it would leave Kontor.
function followLink(e: MouseEvent) {
  const href = (e.target as Element).closest('a')?.getAttribute('href')
  if (!href || HAS_SCHEME_RE.test(href) || !selected.value)
    return
  e.preventDefault()
  const path = resolveLink(selected.value.path, href)
  if (path && docs.value.some(d => d.path === path))
    selectedPath.value = path
  else if (!href.startsWith('#'))
    linkNotice.value = `${href} is not among the documents of this project.`
}
</script>

<template>
  <div class="kh__side" data-testid="project-knowledge">
    <div v-if="folderOptions.length" class="kh-place">
      <AppSelect v-if="folderOptions.length > 1" :model-value="data!.folderId" :options="folderOptions" aria-label="Folder" class="w-full" @update:model-value="pickFolder" />
      <AppSelect v-if="stateOptions.length > 1" id="knowledge-state" :model-value="state" :options="stateOptions" aria-label="Branch or worktree" class="w-full" @update:model-value="pickState" />
    </div>
    <p v-if="notice" class="small" role="status" data-testid="knowledge-notice">
      {{ notice }}
    </p>
    <div v-if="error" class="k-notice k-notice--danger" role="alert" data-testid="knowledge-error">
      <span class="kh-grow">{{ error }}</span>
      <button type="button" class="k-btn k-btn--secondary k-btn--sm" @click="load">
        Retry
      </button>
    </div>
    <div v-if="chips.length > 1" class="kh-chips" role="group" aria-label="Filter documents">
      <button
        v-for="chip in chips"
        :key="chip.id ?? ''"
        type="button"
        class="k-chip"
        data-testid="knowhow-folder"
        :aria-pressed="activeTop === chip.id"
        @click="top = chip.id"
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
      label="Search documents"
      :empty-text="loading ? 'Loading documents…' : docs.length ? 'No document matches.' : data && !data.folders.length ? 'This project has no folder yet.' : 'No documents here.'"
      @select="selectedPath = $event"
    >
      <template #aside="{ item }">
        <span v-if="item.file.untracked" class="k-pill k-pill--idle" title="Git does not hold this file. It is the same on every branch.">Not in git</span>
      </template>
    </KnowHowList>
    <p v-if="data?.truncated" class="small">
      Not every document is listed, there are too many.
    </p>
    <p v-if="cutQuery && cutQuery === query.trim()" class="small" role="status" data-testid="knowledge-cut">
      The search left documents out: there are too many, or they are too large.
    </p>
    <button type="button" class="k-btn k-btn--ghost k-btn--sm kh-configure" data-testid="knowledge-configure" @click="openSettings('projects')">
      Choose which folders count
    </button>
  </div>
  <article v-if="selected" class="kh-note" aria-labelledby="kh-doc-title" data-testid="knowledge-doc">
    <div class="kh-note__meta small">
      <span class="mono-small kh-trunc kh-grow" :title="selected.path">{{ selected.path }}</span>
      <span v-if="selected.mtimeMs">Updated {{ formatRelativeThenDate(new Date(selected.mtimeMs).toISOString()) }}</span>
    </div>
    <h2 id="kh-doc-title" class="title">
      {{ selected.title }}
    </h2>
    <p role="status" class="small kh-note__status">
      {{ linkNotice }}
    </p>
    <p v-if="bodyError" class="kh-note__error" role="alert">
      The document could not be read: {{ bodyError }}
    </p>
    <!-- eslint-disable-next-line vue/no-v-html -- renderMarkdown sanitizes with DOMPurify -->
    <div v-else-if="html" class="kh-note__body markdown-body body" data-testid="knowledge-body" @click="followLink" v-html="html" />
    <pre v-else class="kh-doc-text mono" data-testid="knowledge-body">{{ body }}</pre>
  </article>
</template>

<style scoped>
.kh-place { display: flex; flex-direction: column; gap: var(--space-8); }
.kh-configure { align-self: flex-start; }
.kh-doc-text { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; font-size: 0.8125rem; }
</style>
