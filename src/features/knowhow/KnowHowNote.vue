<script setup lang="ts">
import type { GraphNote } from './knowhow'
import type { NoteRef } from './noteRefs'
import { computed, ref, watch } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { openFleetAgent } from '@/composables/crossLinks'
import { useKontorDock } from '@/composables/kontorDock'
import { useAgents } from '@/features/agents'
import { useObsidianGraph } from '@/features/hub'
import { errorMessage } from '@/utils/errorMessage'
import { formatRelativeThenDate } from '@/utils/format'
import { renderMarkdown } from '@/utils/markdown'
import { agentDisplayStatus, statusLabel } from '@/utils/statusColors'
import { linkedNotes, stripFrontmatter, usersOf } from './knowhow'
import { fetchNote } from './noteRefs'

const props = defineProps<{ note: GraphNote, notes: readonly GraphNote[], refs: readonly NoteRef[] }>()
const emit = defineEmits<{ openNote: [path: string] }>()

const { openInObsidian } = useObsidianGraph()
const { agents } = useAgents({ autoStart: false })
const dock = useKontorDock()

const html = ref('')
const loadError = ref<string | null>(null)
const loading = ref(true)
const actionError = ref('')

// The parent keys this component by path; a re-render with a newer mtime re-reads the body.
// Only the latest read may write: an older one that answers last is dropped.
let latestRead = 0
watch(() => props.note.mtimeMs, async () => {
  const read = ++latestRead
  loading.value = true
  try {
    const n = await fetchNote(props.note.path)
    if (read !== latestRead)
      return
    html.value = renderMarkdown(stripFrontmatter(n.body))
    loadError.value = null
  }
  catch (err) {
    if (read === latestRead)
      loadError.value = errorMessage(err)
  }
  finally {
    if (read === latestRead)
      loading.value = false
  }
}, { immediate: true })

const updated = computed(() => formatRelativeThenDate(new Date(props.note.mtimeMs).toISOString()))
const linked = computed(() => linkedNotes(props.note, props.notes))

const users = computed(() => usersOf(props.refs).map((u) => {
  const agent = agents.value.find(a => a.sessionId === u.sessionId)
  const status = agent ? agentDisplayStatus(agent) : null
  return {
    ...u,
    label: agent ? `${agent.projectName} · ${agent.sessionTitle || 'Session'}` : `Session ${u.sessionId.slice(0, 8)}`,
    status: status ? statusLabel(status) : 'Not running',
    working: status === 'working',
  }
}))

function editWithKontor(): void {
  dock.attach({ kind: 'note', id: props.note.path, label: props.note.title }, { open: true })
}

async function openObsidian(): Promise<void> {
  actionError.value = ''
  const err = await openInObsidian(props.note.path)
  if (err)
    actionError.value = `Could not open the note in Obsidian: ${err}`
}
</script>

<template>
  <article class="kh-note" aria-labelledby="kh-note-title" data-testid="knowhow-note">
    <div class="kh-note__meta small">
      <span class="mono-small kh-trunc kh-grow" :title="note.path" data-testid="knowhow-note-path">{{ note.path }}</span>
      <span>Updated {{ updated }}</span>
    </div>
    <h2 id="kh-note-title" class="title">
      {{ note.title }}
    </h2>
    <div class="kh-note__actions">
      <button type="button" class="k-btn k-btn--secondary" data-testid="knowhow-edit" @click="editWithKontor">
        <AppIcon name="sparkle" />Edit with Kontor session
      </button>
      <button type="button" class="k-btn k-btn--ghost" data-testid="knowhow-open-obsidian" @click="openObsidian">
        <AppIcon name="ext" />Open in Obsidian
      </button>
    </div>
    <p role="status" class="small kh-note__status">
      {{ actionError }}
    </p>
    <div class="kh-note__body markdown-body body" data-testid="knowhow-note-body">
      <p v-if="loadError" class="kh-note__error">
        The note could not be read: {{ loadError }}
      </p>
      <p v-else-if="loading && !html" class="kh-note__soft">
        Loading note…
      </p>
      <!-- eslint-disable-next-line vue/no-v-html -- renderMarkdown sanitizes with DOMPurify -->
      <div v-else v-html="html" />
    </div>
    <div v-if="linked.length" class="kh-note__stack">
      <h3 class="label kh-note__soft">
        Linked notes
      </h3>
      <div class="kh-chips">
        <button v-for="n in linked" :key="n.path" type="button" class="k-chip" data-testid="knowhow-linked" @click="emit('openNote', n.path)">
          <AppIcon name="file" />{{ n.title }}
        </button>
      </div>
    </div>
    <section class="kh-note__stack" aria-labelledby="kh-used-title">
      <h3 id="kh-used-title" class="label kh-note__soft">
        Used by agents · {{ users.length }}
      </h3>
      <div class="k-card kh-pad">
        <ul v-if="users.length" class="kh-rows">
          <li v-for="u in users" :key="u.sessionId" class="k-row" data-testid="knowhow-used">
            <span class="k-dot" :class="{ 'k-dot--working': u.working }" aria-hidden="true" />
            <div class="kh-min0">
              <div class="k-row__title">
                <button type="button" class="row-open" @click="openFleetAgent(u.sessionId)">
                  {{ u.label }}
                </button>
              </div>
              <div class="k-row__meta">
                <span>{{ u.status }}</span>
              </div>
            </div>
            <div class="k-row__aside">
              <span class="k-pill" :class="u.kind === 'wrote' ? 'k-pill--info' : 'k-pill--idle'">{{ u.kind === 'wrote' ? 'Wrote' : 'Read' }}</span>
            </div>
          </li>
        </ul>
        <p v-else class="body kh-empty" data-testid="knowhow-used-empty">
          No agent Kontor tracks has read or written this note.
        </p>
      </div>
    </section>
  </article>
</template>

<style scoped>
.kh-note { display: flex; flex-direction: column; gap: var(--space-16); min-height: 0; min-width: 0; overflow: auto; padding: var(--space-24) var(--space-32); background: var(--surface-1); border: 1px solid var(--line); border-radius: var(--radius-lg); }
.kh-note > * { max-width: 760px; }
.kh-note__meta { display: flex; align-items: center; gap: var(--space-8); color: var(--ink-mute); }
.kh-note__actions { display: flex; flex-wrap: wrap; gap: var(--space-8); }
.kh-note__status:empty { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
.kh-note__status { color: var(--danger); }
.kh-note__body { color: var(--ink); }
.kh-note__body :deep(ul) { list-style: disc; }
.kh-note__body :deep(ol) { list-style: decimal; }
.kh-note__body :deep(h1), .kh-note__body :deep(h2), .kh-note__body :deep(h3) { margin: var(--space-8) 0 var(--space-4); }
.kh-note__error { color: var(--danger); }
.kh-note__soft { color: var(--ink-mute); }
.kh-note__stack { display: flex; flex-direction: column; gap: var(--space-8); }
.title { margin: 0; }
@media (max-width: 900px) {
  .kh-note { padding: var(--space-16); }
}
</style>
