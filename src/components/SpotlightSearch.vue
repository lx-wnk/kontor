<script setup lang="ts">
import type { Agent, PipelineTask } from '../types'
import { computed, inject, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { openNote } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { useOnboarding } from '@/composables/useOnboarding'
import { ACTIVE_VIEWS, pageView, useViewState } from '@/composables/useViewState'
import { useObsidianGraph } from '@/features/hub'
import { useWorkspace } from '@/features/workspace'
import { viewTitle } from '@/utils/navConfig'
import AppModal from './ui/AppModal.vue'

const emit = defineEmits<{
  navigateTask: [task: PipelineTask]
  navigateAgent: [agent: Agent]
  // App.vue owns the spawn dialog.
  newAgent: []
}>()

const { activeView } = useViewState()
const dock = useKontorDock()
const openSettings = inject(OPEN_SETTINGS, undefined)
const { show: showSetup } = useOnboarding()
const { layout } = useWorkspace()
const { status: graphStatus, recentNotes } = useObsidianGraph()

interface Command {
  id: string
  label: string
  run: () => void
}

interface NoteEntry {
  id: string
  path: string
  label: string
  hint: string
}

// A large vault would otherwise slow every keystroke; the matcher only ever sees the freshest slice.
const NOTE_ENTRY_CAP = 2000

function folderOf(path: string): string {
  const i = path.lastIndexOf('/')
  return i < 0 ? 'Notes' : path.slice(0, i)
}

const recentNoteEntries = computed<NoteEntry[]>(() => graphStatus.value === 'ready'
  ? recentNotes(NOTE_ENTRY_CAP).map(n => ({ id: `note:${n.path}`, path: n.path, label: n.title, hint: folderOf(n.path) }))
  : [])

// Derived from ACTIVE_VIEWS so a view added there shows up here without a
// second list to keep in step.
const pageCommands = computed<Command[]>(() => [
  ...ACTIVE_VIEWS.map(view => ({
    id: `view:${view}`,
    label: `Go to ${viewTitle(view)}`,
    run: () => { activeView.value = view },
  })),
  ...layout.value.pages.map(p => ({
    id: `view:${pageView(p.id)}`,
    label: `Go to ${viewTitle(pageView(p.id), layout.value.pages)}`,
    run: () => { activeView.value = pageView(p.id) },
  })),
])

const actionCommands: Command[] = [
  { id: 'action:new-agent', label: 'New agent', run: () => emit('newAgent') },
  { id: 'action:kontor', label: 'Open Kontor session', run: () => dock.show() },
  { id: 'action:settings', label: 'Open settings', run: () => openSettings?.() },
  { id: 'action:setup', label: 'Run setup again', run: showSetup },
]

const open = ref(false)
const query = ref('')
const inputRef = ref<HTMLInputElement | null>(null)
const selectedIdx = ref(0)

// Focus management: store the element that triggered the dialog so we can restore focus on close
let previouslyFocusedElement: Element | null = null

interface SearchResults {
  tasks: PipelineTask[]
  agents: Agent[]
}

const results = ref<SearchResults>({ tasks: [], agents: [] })
const loading = ref(false)
let debounceHandle: ReturnType<typeof setTimeout> | null = null
let abortController: AbortController | null = null

type FlatResult
  = | { type: 'task', item: PipelineTask }
    | { type: 'agent', item: Agent }
    | { type: 'note', item: NoteEntry }
    | { type: 'command', item: Command }

const needle = computed(() => query.value.trim().toLowerCase())
const matches = (label: string) => label.toLowerCase().includes(needle.value)

const matchingNotes = computed(() => needle.value ? recentNoteEntries.value.filter(n => matches(n.label)) : [])

interface Group { label: string, kind: string, results: FlatResult[] }

// Pages and actions are listed before anything is typed; the rest needs a query.
const groups = computed<Group[]>(() => [
  { label: 'Tasks', kind: 'Task', results: results.value.tasks.map(t => ({ type: 'task' as const, item: t })) },
  { label: 'Agents', kind: 'Agent', results: results.value.agents.map(a => ({ type: 'agent' as const, item: a })) },
  { label: 'Notes', kind: 'Note', results: matchingNotes.value.map(n => ({ type: 'note' as const, item: n })) },
  { label: 'Pages', kind: 'Page', results: pageCommands.value.filter(c => matches(c.label)).map(c => ({ type: 'command' as const, item: c })) },
  { label: 'Actions', kind: 'Action', results: actionCommands.filter(c => matches(c.label)).map(c => ({ type: 'command' as const, item: c })) },
].filter(g => g.results.length > 0))

const flatResults = computed((): FlatResult[] => groups.value.flatMap(g => g.results))

function resultKey(r: FlatResult): string {
  return r.type === 'task' ? `task-${r.item.id}` : r.type === 'agent' ? `agent-${r.item.sessionId}` : r.item.id
}

function resultLabel(r: FlatResult): string {
  return r.type === 'task' ? r.item.title : r.type === 'agent' ? r.item.projectName : r.item.label
}

function resultHint(r: FlatResult): string {
  return r.type === 'task' ? r.item.currentStage : r.type === 'agent' ? r.item.status : r.type === 'note' ? r.item.hint : ''
}

function resultTestId(r: FlatResult): string | undefined {
  return r.type === 'note' ? `spotlight-${r.item.id}` : r.type === 'command' ? `spotlight-command-${r.item.id}` : undefined
}

// Text that matches nothing goes to the Kontor session dock, which sends it once open.
const handingOff = computed(() =>
  needle.value.length > 0 && !loading.value && flatResults.value.length === 0,
)

// Clamp selectedIdx when results shrink to avoid out-of-bounds
watch(flatResults, (newResults) => {
  selectedIdx.value = Math.min(selectedIdx.value, Math.max(0, newResults.length - 1))
})

async function search(q: string) {
  abortController?.abort()
  abortController = new AbortController()

  if (!q.trim()) {
    results.value = { tasks: [], agents: [] }
    return
  }
  loading.value = true
  try {
    const res = await fetch(`/api/search?q=${encodeURIComponent(q)}&type=all&limit=10`, {
      signal: abortController.signal,
    })
    if (!res.ok) {
      results.value = { tasks: [], agents: [] }
      return
    }
    results.value = await res.json() as SearchResults
    selectedIdx.value = 0
  }
  catch (e) {
    if (e instanceof Error && e.name === 'AbortError')
      return // ignore aborted requests
    results.value = { tasks: [], agents: [] }
  }
  finally {
    loading.value = false
  }
}

function activate(result: FlatResult) {
  closeDialog()
  if (result.type === 'task')
    emit('navigateTask', result.item)
  else if (result.type === 'agent')
    emit('navigateAgent', result.item)
  else if (result.type === 'note')
    openNote(result.item.path)
  else
    result.item.run()
}

function handOff() {
  const text = query.value.trim()
  if (!text)
    return
  closeDialog()
  dock.queue(text)
  dock.show()
}

function openDialog() {
  previouslyFocusedElement = document.activeElement
  selectedIdx.value = 0
  open.value = true
  // AppModal focuses its own panel on the tick it opens; the field takes focus on the next one.
  void nextTick(() => nextTick(() => inputRef.value?.focus()))
}

// The topbar's Search button opens the same dialog as ⌘K.
defineExpose({ open: openDialog })

function closeDialog() {
  open.value = false
  query.value = ''
  results.value = { tasks: [], agents: [] }
  // Restore focus to the element that was focused before the dialog opened
  if (previouslyFocusedElement instanceof HTMLElement) {
    previouslyFocusedElement.focus()
  }
}

watch(query, (q) => {
  if (debounceHandle)
    clearTimeout(debounceHandle)
  debounceHandle = setTimeout(() => {
    search(q).catch(() => {
      results.value = { tasks: [], agents: [] }
    })
  }, 200)
})

function onKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key === 'k') {
    e.preventDefault()
    if (open.value)
      closeDialog()
    else
      openDialog()
    return
  }
  if (!open.value)
    return
  if (e.key === 'Escape') {
    closeDialog()
    return
  }
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    selectedIdx.value = Math.min(selectedIdx.value + 1, flatResults.value.length - 1)
    return
  }
  if (e.key === 'ArrowUp') {
    e.preventDefault()
    selectedIdx.value = Math.max(selectedIdx.value - 1, 0)
    return
  }
  if (e.key === 'Enter') {
    e.preventDefault()
    if (handingOff.value) {
      handOff()
      return
    }
    const selected = flatResults.value[selectedIdx.value]
    if (!selected)
      return
    activate(selected)
  }
}

watch(selectedIdx, async (i) => {
  await nextTick()
  document.getElementById(`spotlight-opt-${i}`)?.scrollIntoView?.({ block: 'nearest' })
})

onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <AppModal :open="open" :z-index="2000" size="auto" labelled-by="spotlight-search-label" @close="closeDialog">
    <div class="k-card pal">
      <span id="spotlight-search-label" class="sr-only">Search pages, actions, tasks, agents and notes</span>
      <!-- Live region for result count -->
      <div aria-live="polite" class="sr-only">
        {{ flatResults.length }} results
      </div>
      <div class="pal__head">
        <kbd class="k-kbd" aria-hidden="true">⌘K</kbd>
        <input
          ref="inputRef"
          v-model="query"
          type="text"
          role="combobox"
          :aria-expanded="flatResults.length > 0"
          aria-controls="spotlight-listbox"
          aria-autocomplete="list"
          :aria-activedescendant="flatResults.length > 0 ? `spotlight-opt-${selectedIdx}` : undefined"
          placeholder="Search pages, actions, tasks and agents…"
          class="pal__input"
        >
        <span v-if="loading" class="small text-fg-mute">Searching…</span>
      </div>
      <div
        id="spotlight-listbox"
        role="listbox"
        :aria-busy="loading"
        class="pal__list"
      >
        <template v-for="(g, gi) in groups" :key="g.label">
          <div role="presentation" class="label text-fg-mute pal__group" :class="{ 'pal__group--next': gi > 0 }">
            {{ g.label }}
          </div>
          <div
            v-for="r in g.results"
            :id="`spotlight-opt-${flatResults.indexOf(r)}`"
            :key="resultKey(r)"
            role="option"
            tabindex="-1"
            :aria-selected="selectedIdx === flatResults.indexOf(r)"
            :data-testid="resultTestId(r)"
            class="pal__item"
            @click="activate(r)"
            @mouseenter="selectedIdx = flatResults.indexOf(r)"
          >
            <span class="small text-fg-mute pal__kind">{{ g.kind }}</span>
            <span class="truncate flex-1">{{ resultLabel(r) }}</span>
            <span v-if="resultHint(r)" class="small text-fg-mute">{{ resultHint(r) }}</span>
          </div>
        </template>

        <p
          v-if="handingOff"
          data-testid="spotlight-kontor"
          class="pal__empty small text-fg-mute"
        >
          Nothing matched. ↵ asks the Kontor session.
        </p>
      </div>
      <div class="pal__foot small text-fg-mute">
        <span>↑↓ navigate</span>
        <span>↵ open or ask Kontor</span>
        <span>Esc close</span>
      </div>
    </div>
  </AppModal>
</template>

<style scoped>
.pal { width: min(560px, calc(100vw - 2 * var(--space-16))); overflow: hidden; box-shadow: var(--shadow-overlay); }
.pal__head { display: flex; align-items: center; gap: var(--space-8); padding: var(--space-8) var(--space-16); border-bottom: 1px solid var(--line); }
.pal__input { flex: 1; min-width: 0; height: var(--size-control); border: 0; background: transparent; color: var(--ink); font: 0.875rem/1.25rem var(--font-sans); }
.pal__input:focus-visible { outline: none; }
.pal__head:focus-within { box-shadow: inset 0 -2px 0 var(--focus); }
.pal__input::placeholder { color: var(--ink-mute); }
.pal__list { display: flex; flex-direction: column; max-height: min(440px, 60vh); overflow: auto; padding: var(--space-8); }
.pal__group { padding: var(--space-4) var(--space-8); }
.pal__group--next { margin-top: var(--space-8); }
.pal__item { display: flex; align-items: center; gap: var(--space-8); min-height: var(--size-control); padding: 0 var(--space-8); border-radius: var(--radius-md); color: var(--ink); font-weight: 500; cursor: pointer; }
.pal__item[aria-selected="true"] { background: var(--surface-3); }
.pal__kind { width: 3.5rem; flex: none; }
.pal__empty { padding: var(--space-16) var(--space-8); }
.pal__foot { display: flex; gap: var(--space-16); padding: var(--space-8) var(--space-16); border-top: 1px solid var(--line); }
</style>
