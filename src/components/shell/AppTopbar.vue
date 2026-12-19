<script setup lang="ts">
import OfflineBadge from '../OfflineBadge.vue'
import UpdateBadge from './UpdateBadge.vue'

defineProps<{
  title: string
  dockOpen: boolean
}>()
defineEmits<{
  openSearch: []
  toggleDock: []
}>()
</script>

<template>
  <header class="h-12 shrink-0 flex items-center gap-3 px-4 border-b border-line bg-card">
    <h1 class="text-[0.9375rem] font-semibold text-fg truncate">
      {{ title }}
    </h1>
    <div class="ml-auto flex items-center gap-3">
      <button type="button" data-testid="topbar-search" class="k-btn k-btn--ghost" aria-keyshortcuts="Control+K Meta+K" @click="$emit('openSearch')">
        Search <kbd class="k-kbd" aria-hidden="true">⌘K</kbd>
      </button>
      <button
        type="button"
        data-testid="topbar-dock"
        class="k-btn k-btn--ghost"
        aria-keyshortcuts="Control+J Meta+J"
        :aria-pressed="dockOpen"
        @click="$emit('toggleDock')"
      >
        Kontor session <kbd class="k-kbd" aria-hidden="true">⌘J</kbd>
      </button>
      <slot name="cta" />
      <UpdateBadge />
      <OfflineBadge />
    </div>
  </header>
</template>
