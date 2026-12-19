<script setup lang="ts">
import type { SessionInfo } from '@/composables/useSessions'
import { computed, onMounted, onUnmounted, ref } from 'vue'
import SessionDetailModal from '@/components/SessionDetailModal.vue'
import { useServerConfig } from '@/composables/useServerConfig'
import { useSessions } from '@/composables/useSessions'
import { formatCost, formatRelativeThenDate, shortModel } from '@/utils/format'

// Stub of the History page: today's past-sessions list (search + resume) as a
// page instead of a dialog, until the History stream replaces it.
const { homedir: homeDir } = useServerConfig()
const { sessions, loading: isLoading, refetch: loadSessions } = useSessions()

const search = ref('')
const selectedSession = ref<SessionInfo | null>(null)

const filtered = computed(() => {
  const q = search.value.toLowerCase()
  // Exclude currently running sessions — they don't need resuming
  const inactive = sessions.value.filter(s => !s.isRunning)
  if (!q)
    return inactive
  return inactive.filter(s =>
    s.projectName.toLowerCase().includes(q)
    || s.projectPath.toLowerCase().includes(q)
    || (s.firstPrompt && s.firstPrompt.toLowerCase().includes(q)),
  )
})

function shortenPath(path: string): string {
  if (homeDir.value && path.startsWith(homeDir.value)) {
    return `~${path.slice(homeDir.value.length)}`
  }
  return path
}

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
  <section data-testid="history-view" aria-label="Past sessions" class="max-w-3xl">
    <div>
      <div class="mb-3">
        <input
          v-model="search"
          aria-label="Filter past sessions"
          class="w-full bg-app border border-line rounded text-fg text-[0.8125rem] px-2.5 py-2 focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-accent focus-visible:border-accent placeholder:text-fg-faint"
          type="text"
          placeholder="Filter by project or prompt..."
        >
      </div>

      <p v-if="isLoading" class="text-center py-12 text-fg-mute text-sm">
        Loading sessions...
      </p>
      <p v-else-if="filtered.length === 0" class="text-center py-12 text-fg-mute text-sm">
        No sessions found.
      </p>

      <div v-else class="flex flex-col gap-2">
        <div
          v-for="s in filtered"
          :key="s.sessionId"
          class="bg-app border border-line rounded-md px-3 py-2.5 cursor-pointer hover:border-slate-400 dark:hover:border-slate-600 transition-colors"
          @click="selectedSession = s"
        >
          <p v-if="s.firstPrompt" class="text-sm font-semibold text-fg line-clamp-2 mb-1 leading-snug">
            {{ s.firstPrompt }}
          </p>
          <span v-else class="text-sm font-semibold text-fg mb-1 block">{{ s.projectName }}</span>

          <code class="font-mono text-xs text-fg-mute truncate block mb-1.5">{{ shortenPath(s.projectPath) }}</code>

          <pre v-if="s.lastResponse" class="text-[0.6875rem] font-mono text-fg-mute bg-card border-l-2 border-line px-2 py-1.5 mb-2 rounded-r leading-relaxed whitespace-pre-wrap break-words max-h-[5.5lh] overflow-y-auto">{{ s.lastResponse }}</pre>

          <div class="flex flex-wrap gap-1.5 items-center">
            <span v-if="s.model" class="text-[0.625rem] px-1.5 py-px rounded bg-raised text-fg-mute uppercase tracking-wide font-mono">{{ shortModel(s.model) }}</span>
            <span v-if="s.costEstimate > 0" class="text-[0.625rem] px-1.5 py-px rounded bg-raised text-green-600 dark:text-green-400 font-mono">{{ formatCost(s.costEstimate) }}</span>
            <span class="text-[0.625rem] px-1.5 py-px rounded bg-raised text-fg-mute font-mono" :title="s.sessionId">{{ s.sessionId.slice(0, 8) }}</span>
            <span class="ml-auto text-[0.625rem] text-fg-mute">{{ formatRelativeThenDate(s.lastModified) }}</span>
          </div>
        </div>
      </div>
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
