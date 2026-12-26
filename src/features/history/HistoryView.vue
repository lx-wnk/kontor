<script setup lang="ts">
import type { SessionInfo } from '@/composables/useSessions'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import SessionDetailModal from '@/components/SessionDetailModal.vue'
import { useServerConfig } from '@/composables/useServerConfig'
import { useSessions } from '@/composables/useSessions'
import { COST_UNKNOWN_TITLE, formatCost, formatRelativeThenDate } from '@/utils/format'
import { filterSessions, sessionOutcome, sessionWhere } from './historyRows'

const { homedir: homeDir } = useServerConfig()
const { sessions, loading: isLoading, refetch: loadSessions } = useSessions()

const search = ref('')
const selectedSession = ref<SessionInfo | null>(null)

const filtered = computed(() => filterSessions(sessions.value, search.value))

let refreshInterval: ReturnType<typeof setInterval> | null = null
onMounted(() => {
  loadSessions()
  refreshInterval = setInterval(loadSessions, 15_000)
})
onUnmounted(() => {
  if (refreshInterval)
    clearInterval(refreshInterval)
})
</script>

<template>
  <section data-testid="history-view" aria-label="Past sessions" class="flex flex-col gap-6 max-w-[1200px] mx-auto w-full">
    <label class="k-field max-w-[360px] w-full">
      <span class="k-field__label">Search sessions</span>
      <input
        v-model="search"
        class="k-input"
        type="search"
        placeholder="Title or project"
        autocomplete="off"
      >
    </label>

    <p v-if="isLoading && sessions.length === 0" class="small muted" role="status">
      Loading sessions…
    </p>

    <div v-else class="k-card p-2 overflow-x-auto">
      <table class="w-full border-collapse">
        <thead>
          <tr class="label muted text-left">
            <th scope="col" class="px-4 py-2 border-b border-line">
              Session
            </th>
            <th scope="col" class="px-4 py-2 border-b border-line max-sm:hidden">
              Project
            </th>
            <th scope="col" class="px-4 py-2 border-b border-line max-lg:hidden">
              Where
            </th>
            <th scope="col" class="px-4 py-2 border-b border-line max-sm:hidden">
              Ended
            </th>
            <th scope="col" class="px-4 py-2 border-b border-line text-right">
              Cost
            </th>
            <th scope="col" class="px-4 py-2 border-b border-line">
              Outcome
            </th>
          </tr>
        </thead>
        <tbody class="[&>tr:first-child>td]:border-t-0">
          <tr v-if="filtered.length === 0">
            <td colspan="6" class="text-center text-fg-soft p-8" data-testid="history-empty">
              <template v-if="search.trim()">
                No past sessions match “{{ search.trim() }}”. Clear the search to see all.
              </template>
              <template v-else>
                No past sessions yet.
              </template>
            </td>
          </tr>
          <tr v-for="s in filtered" :key="s.sessionId" class="hover:bg-raised">
            <td class="px-4 py-2 border-t border-line font-medium max-w-[28rem]">
              <button
                type="button"
                data-testid="history-open"
                class="text-left max-w-full truncate rounded focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent"
                :title="s.sessionId"
                @click="selectedSession = s"
              >
                {{ s.firstPrompt || s.projectName }}
              </button>
            </td>
            <td class="px-4 py-2 border-t border-line max-sm:hidden">
              {{ s.projectName }}
            </td>
            <td class="px-4 py-2 border-t border-line max-lg:hidden">
              <span class="k-where">{{ sessionWhere(s) }}</span>
            </td>
            <td class="px-4 py-2 border-t border-line small muted max-sm:hidden">
              {{ formatRelativeThenDate(s.lastModified) }}
            </td>
            <td class="px-4 py-2 border-t border-line k-mono small text-right" :title="s.costUnknown ? COST_UNKNOWN_TITLE : undefined">
              {{ formatCost(s.costEstimate, s.costUnknown) }}
            </td>
            <td class="px-4 py-2 border-t border-line">
              <span class="k-pill" :class="`k-pill--${sessionOutcome(s).tone}`">{{ sessionOutcome(s).label }}</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <SessionDetailModal
    :open="selectedSession !== null"
    :session="selectedSession"
    :home-dir="homeDir"
    @close="selectedSession = null"
    @resumed="selectedSession = null; loadSessions()"
  />
</template>
