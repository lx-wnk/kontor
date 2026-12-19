<script setup lang="ts">
import OfflineBadge from '../OfflineBadge.vue'
import AppIcon from '../ui/AppIcon.vue'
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
  <header class="h-12 shrink-0 flex items-center gap-2 pl-6 pr-4 max-[800px]:pl-4 border-b border-[var(--line)]">
    <h1 class="title min-w-0 truncate">
      {{ title }}
    </h1>
    <div class="ml-auto flex items-center gap-2">
      <button type="button" data-testid="topbar-search" class="k-btn k-btn--ghost max-[800px]:!w-8 max-[800px]:!px-0 max-[800px]:justify-center" aria-label="Search" title="Search (⌘K)" aria-keyshortcuts="Control+K Meta+K" @click="$emit('openSearch')">
        <AppIcon name="search" /><span class="max-[800px]:hidden">Search</span> <kbd class="k-kbd max-[800px]:hidden" aria-hidden="true">⌘K</kbd>
      </button>
      <button
        type="button"
        data-testid="topbar-dock"
        class="k-btn k-btn--ghost max-[800px]:!w-8 max-[800px]:!px-0 max-[800px]:justify-center"
        aria-label="Kontor session"
        title="Kontor session (⌘J)"
        aria-keyshortcuts="Control+J Meta+J"
        :aria-pressed="dockOpen"
        @click="$emit('toggleDock')"
      >
        <AppIcon name="sparkle" /><span class="max-[800px]:hidden">Kontor session</span> <kbd class="k-kbd max-[800px]:hidden" aria-hidden="true">⌘J</kbd>
      </button>
      <slot name="cta" />
      <UpdateBadge />
      <OfflineBadge />
    </div>
  </header>
</template>
