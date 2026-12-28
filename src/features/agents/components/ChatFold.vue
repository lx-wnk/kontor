<script setup lang="ts">
import AppIcon from '@/components/ui/AppIcon.vue'

defineProps<{ label: string }>()
</script>

<!-- One folded line of the conversation. The browser keeps it open or closed, so live updates never fold it back. -->
<template>
  <details class="chat-fold">
    <summary>
      <AppIcon name="chevron" class="chat-fold__mark" />
      <span class="min-w-0 flex-1">{{ label }}</span>
      <slot name="aside" />
    </summary>
    <div class="chat-fold__body">
      <slot />
    </div>
  </details>
</template>

<style scoped>
.chat-fold { flex: none; border: 1px solid var(--line); border-radius: var(--radius-md); background: var(--surface-1); }
.chat-fold > summary { display: flex; align-items: center; gap: var(--space-8); padding: var(--space-8) var(--space-16) var(--space-8) var(--space-8); border-radius: var(--radius-md); color: var(--ink-soft); cursor: pointer; list-style: none; }
.chat-fold > summary::-webkit-details-marker { display: none; }
.chat-fold > summary:hover { background: var(--surface-2); color: var(--ink); }
.chat-fold > summary:focus-visible { outline: 2px solid var(--focus); outline-offset: -2px; }
.chat-fold[open] > summary .chat-fold__mark { transform: rotate(90deg); }
.chat-fold__body { padding: 0 var(--space-16) var(--space-8) var(--space-32); }
</style>
