<script setup lang="ts">
import type { SessionInfo } from '../composables/useSessions'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useSessions } from '../composables/useSessions'
import { formatCost, formatRelativeThenDate, shortModel } from '../utils/format'
import SessionDetailModal from './SessionDetailModal.vue'
import AppModal from './ui/AppModal.vue'
import AppModalHeader from './ui/AppModalHeader.vue'

const props = defineProps<{ open: boolean, homeDir: string }>()
const emit = defineEmits<{ close: [] }>()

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
  if (props.homeDir && path.startsWith(props.homeDir)) {
    return `~${path.slice(props.homeDir.length)}`
  }
  return path
}

let refreshInterval: ReturnType<typeof setInterval> | null = null

watch(() => props.open, (isOpen) => {
  if (isOpen) {
    loadSessions()
    refreshInterval = setInterval(loadSessions, 15_000)
  }
  else {
    if (refreshInterval) {
      clearInterval(refreshInterval)
      refreshInterval = null
    }
  }
})

onUnmounted(() => {
  if (refreshInterval)
    clearInterval(refreshInterval)
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open)
    emit('close')
}
onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <AppModal :open="open" width="600px" @close="emit('close')">
    <AppModalHeader title="Past Sessions" @close="emit('close')" />

    <div class="flex-1 min-h-0 overflow-y-auto p-5">
      <div class="mb-3">
        <input
          v-model="search"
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
  </AppModal>

  <SessionDetailModal
    :open="selectedSession !== null"
    :session="selectedSession"
    :home-dir="homeDir"
    @close="selectedSession = null"
    @resumed="selectedSession = null; loadSessions()"
  />
</template>
