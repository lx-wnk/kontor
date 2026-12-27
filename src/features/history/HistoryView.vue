<script setup lang="ts">
import type { HistorySessionRow, HistorySessionsPage } from './historyApi'
import { onUnmounted, ref, watch } from 'vue'
import SessionDetailModal from '@/components/SessionDetailModal.vue'
import TablePager from '@/components/ui/TablePager.vue'
import { useServerConfig } from '@/composables/useServerConfig'
import { useVisibilityPolling } from '@/composables/useVisibilityPolling'
import { estimateMark } from '@/features/insights'
import { errorMessage } from '@/utils/errorMessage'
import { formatCost, formatRelativeThenDate, formatUptime } from '@/utils/format'
import { fetchHistorySessions } from './historyApi'

const REFRESH_MS = 15_000
const SEARCH_DEBOUNCE_MS = 250

const { homedir: homeDir } = useServerConfig()

const search = ref('')
const query = ref('')
const offset = ref(0)
const page = ref<HistorySessionsPage | null>(null)
const error = ref<string | null>(null)
/** The conversations are still being read for a new search; page holds the matches by title and project. */
const searching = ref(false)
const selectedSession = ref<HistorySessionRow | null>(null)

let controller: AbortController | null = null
let searched = ''
async function load() {
  controller?.abort()
  const { signal } = controller = new AbortController()
  const text = query.value
  searching.value = text !== '' && text !== searched
  try {
    if (searching.value) {
      searched = '' // page no longer holds the last search
      page.value = await fetchHistorySessions(text, false, offset.value, signal)
    }
    const next = await fetchHistorySessions(text, text !== '', offset.value, signal)
    searched = text
    if (next.rows.length === 0 && next.offset > 0) {
      offset.value = 0 // the list shrank below this page; the watcher loads the first one
      return
    }
    page.value = next
    error.value = null
  }
  catch (e) {
    if (!signal.aborted)
      error.value = errorMessage(e, 'unknown error')
  }
  finally {
    if (!signal.aborted) {
      searching.value = false
      controller = null
    }
  }
}
/** Leaves a load that takes longer than the interval alone. */
function refresh() {
  if (!controller)
    return load()
}

let debounce: ReturnType<typeof setTimeout> | undefined
watch(search, (value) => {
  clearTimeout(debounce)
  debounce = setTimeout(() => {
    query.value = value.trim()
    offset.value = 0
  }, SEARCH_DEBOUNCE_MS)
})
watch([query, offset], load)
useVisibilityPolling(refresh, REFRESH_MS)
onUnmounted(() => {
  clearTimeout(debounce)
  controller?.abort()
})

const costMark = (s: HistorySessionRow) => estimateMark(s.costSource, s.costUnknownModel)
const timeMark = (s: HistorySessionRow) => estimateMark(s.agentTimeSource)
const hasCost = (s: HistorySessionRow) => s.costSource !== ''
const hasAgentTime = (s: HistorySessionRow) => hasCost(s) && s.agentTimeSource !== 'legacy'
</script>

<template>
  <section data-testid="history-view" aria-label="Past sessions" class="flex flex-col gap-6 max-w-[1200px] mx-auto w-full">
    <label class="k-field max-w-[360px] w-full">
      <span class="k-field__label">Search sessions</span>
      <input
        v-model="search"
        class="k-input"
        type="search"
        placeholder="Title, project or words you remember"
        autocomplete="off"
      >
    </label>
    <p class="small muted -mt-4 empty:hidden" role="status" data-testid="history-searching">
      {{ searching ? 'Searching the conversations…' : '' }}
    </p>

    <p v-if="error" class="small text-danger-text" role="alert" data-testid="history-error">
      Couldn’t load the sessions ({{ error }}). Kontor tries again every few seconds.
    </p>
    <p v-else-if="!page" class="small muted" role="status">
      Loading sessions…
    </p>

    <div v-if="page">
      <div class="k-card p-2 overflow-x-auto">
        <table class="w-full border-collapse">
          <thead>
            <tr class="label muted text-left">
              <th scope="col" class="px-4 py-2 border-b border-line">
                Session
              </th>
              <th scope="col" class="px-4 py-2 border-b border-line max-sm:hidden">
                Project
              </th>
              <th scope="col" class="px-4 py-2 border-b border-line max-sm:hidden">
                Ended
              </th>
              <th scope="col" class="px-4 py-2 border-b border-line text-right whitespace-nowrap max-lg:hidden">
                Agent time
              </th>
              <th scope="col" class="px-4 py-2 border-b border-line text-right">
                Cost
              </th>
            </tr>
          </thead>
          <tbody class="[&>tr:first-child>td]:border-t-0">
            <tr v-if="page.rows.length === 0 && !error">
              <td colspan="5" class="text-center text-fg-soft p-8" data-testid="history-empty">
                <template v-if="searching">
                  No title or project matches “{{ query }}”.
                </template>
                <template v-else-if="query">
                  No past sessions match “{{ query }}”. Clear the search to see all.
                </template>
                <template v-else>
                  No past sessions yet.
                </template>
              </td>
            </tr>
            <tr v-for="s in page.rows" :key="s.sessionId" class="hover:bg-raised">
              <td class="px-4 py-2 border-t border-line font-medium w-full max-w-0">
                <button
                  type="button"
                  data-testid="history-open"
                  class="block text-left max-w-full truncate rounded focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent"
                  :title="s.title || s.sessionId"
                  @click="selectedSession = s"
                >
                  {{ s.title || s.sessionId }}
                </button>
                <p v-if="s.snippet" class="small muted font-normal line-clamp-2 break-words" data-testid="history-snippet">
                  {{ s.snippet.before }}<mark>{{ s.snippet.match }}</mark>{{ s.snippet.after }}
                </p>
              </td>
              <td class="px-4 py-2 border-t border-line max-w-[14rem] truncate max-sm:hidden" :title="s.projectPath">
                {{ s.projectName || '—' }}
              </td>
              <td class="px-4 py-2 border-t border-line small muted whitespace-nowrap max-sm:hidden">
                {{ formatRelativeThenDate(s.recordedAt) }}
              </td>
              <td class="px-4 py-2 border-t border-line k-mono small text-right whitespace-nowrap max-lg:hidden" :title="timeMark(s).title">
                <template v-if="hasAgentTime(s)">
                  {{ timeMark(s).prefix }}<span v-if="timeMark(s).srLabel" class="sr-only">{{ timeMark(s).srLabel }}</span>{{ formatUptime(Math.floor(s.agentMs / 1000)) }}
                </template>
                <template v-else>
                  —
                </template>
              </td>
              <td class="px-4 py-2 border-t border-line k-mono small text-right whitespace-nowrap" :title="hasCost(s) ? costMark(s).title : 'No cost recorded yet'">
                <template v-if="hasCost(s)">
                  {{ costMark(s).prefix }}<span v-if="costMark(s).srLabel" class="sr-only">{{ costMark(s).srLabel }}</span>{{ formatCost(s.costUsd, s.costUnknownModel) }}
                </template>
                <template v-else>
                  —
                </template>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePager :total="page.total" :limit="page.limit" :offset="page.offset" @page="offset = $event" />
    </div>
  </section>

  <SessionDetailModal
    :open="selectedSession !== null"
    :session="selectedSession"
    :find="selectedSession?.snippet?.match"
    :home-dir="homeDir"
    @close="selectedSession = null"
    @resumed="selectedSession = null; load()"
  />
</template>
