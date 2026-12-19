<script setup lang="ts">
import AppIcon from '../ui/AppIcon.vue'

defineProps<{
  icon: string
  label: string
  active: boolean
  expanded: boolean
  disabled?: boolean
  quiet?: boolean
}>()
defineEmits<{ select: [] }>()
</script>

<template>
  <button
    type="button"
    :disabled="disabled"
    class="k-nav__item w-full disabled:opacity-50 disabled:cursor-not-allowed"
    :class="{ 'text-[var(--ink-mute)]': quiet }"
    :aria-current="active ? 'page' : undefined"
    :title="!expanded ? label : undefined"
    @click="$emit('select')"
  >
    <AppIcon :name="icon" />
    <span
      class="truncate transition-opacity duration-150 motion-reduce:transition-none"
      :class="expanded ? 'opacity-100 delay-75' : 'opacity-0 delay-0'"
    >{{ label }}</span>
    <!-- Collapsed, the count stays visible as a corner badge so a gold "needs you" never hides in the rail. -->
    <span
      class="ml-auto whitespace-nowrap transition-opacity duration-150 motion-reduce:transition-none"
      :class="expanded ? 'opacity-100 delay-75' : 'absolute -top-0.5 -right-0.5 ml-0 scale-75 [&>.k-count:not(.k-count--signal)]:hidden'"
    ><slot name="badge" /></span>
  </button>
</template>
