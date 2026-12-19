<script setup lang="ts">
defineProps<{
  label: string
  showDivider: boolean
  expanded: boolean
}>()
</script>

<template>
  <div data-testid="nav-group-slot" class="relative h-8 shrink-0 overflow-hidden">
    <span
      class="k-nav__group absolute inset-0 !py-0 flex items-center whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
      :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
    >
      {{ label }}
    </span>
    <span
      v-if="showDivider"
      aria-hidden="true"
      data-testid="nav-group-divider"
      class="absolute inset-0 flex items-center justify-center transition-opacity duration-150 motion-reduce:transition-none"
      :class="expanded ? 'opacity-0 delay-0' : 'opacity-100 delay-75'"
    >
      <span class="h-px w-6 bg-[var(--line)]" />
    </span>
  </div>
</template>
