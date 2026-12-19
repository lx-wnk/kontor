<script setup lang="ts">
// shortcut: deep imports until the knowhow folder has a barrel (INT request in the S5 report).
// eslint-disable-next-line boundary/feature-internals
import type { NoteRef } from '@/features/knowhow/noteRefs'
import { computed, inject } from 'vue'
import { noteFocusPath, openNote } from '@/composables/crossLinks'
import { OPEN_SETTINGS } from '@/composables/openTask'
import { useViewState } from '@/composables/useViewState'
import { useAgents } from '@/features/agents'
// eslint-disable-next-line boundary/feature-internals
import { useNoteRefs } from '@/features/knowhow/noteRefs'
import { formatRelativeThenDate } from '@/utils/format'
import { agentLabel, noteTitle, recentWrites } from './zentrale'

const NOTE_ROWS = 3

const { refs, configured } = useNoteRefs()
const { agents } = useAgents({ autoStart: false })
const { activeView } = useViewState()
const openSettings = inject(OPEN_SETTINGS, undefined)

const rows = computed(() => recentWrites(refs.value, NOTE_ROWS))

function updatedBy(r: NoteRef): string {
  const a = agents.value.find(x => x.sessionId === r.sessionId)
  return `Updated by ${a ? agentLabel(a) : 'an ended session'} · ${formatRelativeThenDate(new Date(r.atMs).toISOString())}`
}

function openAll() {
  noteFocusPath.value = null
  activeView.value = 'knowhow'
}
</script>

<template>
  <section data-testid="zentrale-knowhow" class="k-card" aria-labelledby="zentrale-knowhow-title">
    <div class="k-card__head">
      <h3 id="zentrale-knowhow-title" class="k-card__title">
        Know-how
      </h3>
      <button v-if="configured" type="button" class="k-btn k-btn--ghost k-btn--sm" @click="openAll">
        All notes <span aria-hidden="true" class="z-chevron">›</span>
      </button>
    </div>
    <div v-if="!configured" class="z-empty">
      <p class="body text-fg-soft">
        Connect your Obsidian vault to see the notes your agents read and write.
      </p>
      <button v-if="openSettings" type="button" class="k-btn k-btn--secondary k-btn--sm" @click="openSettings('obsidian')">
        Configure Obsidian
      </button>
    </div>
    <div v-else-if="rows.length" class="z-links">
      <button v-for="r in rows" :key="r.path" type="button" data-testid="zentrale-knowhow-row" class="z-link-row" @click="openNote(r.path)">
        <span class="min-w-0 flex-1">
          <span class="body-strong z-line">{{ noteTitle(r.path) }}</span>
          <span class="small text-fg-mute z-line">{{ updatedBy(r) }}</span>
        </span>
        <span aria-hidden="true" class="z-chevron">›</span>
      </button>
    </div>
    <p v-else class="k-card__body body text-fg-soft">
      No agent has changed a note yet.
    </p>
  </section>
</template>
