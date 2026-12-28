<script setup lang="ts">
// The words only while the sidebar is pinned open. The rail and its hover expansion
// share the thin divider, so no item moves under the pointer.
defineProps<{
  label: string
  showDivider: boolean
  captioned: boolean
}>()
</script>

<template>
  <div v-if="captioned" data-testid="nav-group-caption" class="h-8 shrink-0 flex items-center">
    <span class="k-nav__group py-0 whitespace-nowrap">{{ label }}</span>
  </div>
  <div v-else-if="showDivider" aria-hidden="true" data-testid="nav-group-divider" class="h-3 shrink-0 flex items-center px-1">
    <span class="h-px w-full bg-[var(--line)]" />
  </div>
</template>
