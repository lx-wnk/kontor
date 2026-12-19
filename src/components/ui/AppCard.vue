<script setup lang="ts">
withDefaults(defineProps<{
  surface?: 'card' | 'app'
  radius?: 'md' | 'lg'
  interactive?: boolean
  lift?: boolean
}>(), {
  surface: 'card',
  radius: 'lg',
  interactive: false,
  lift: false,
})

const slots = defineSlots<{
  default?: () => unknown
  header?: () => unknown
}>()

// Literal class strings so Tailwind v4 can statically extract all utilities.
const surfaceClasses = {
  card: '',
  app: '!bg-[var(--bg)]',
} as const

const radiusClasses = {
  md: '!rounded-md',
  lg: '',
} as const
</script>

<template>
  <div
    class="k-card overflow-hidden"
    :class="[
      surfaceClasses[surface],
      radiusClasses[radius],
      interactive && 'transition-all hover:border-[var(--line-strong)]',
      interactive && lift && 'hover:-translate-y-px',
      interactive && !lift && 'hover:shadow-card-hover',
    ]"
  >
    <div v-if="slots.header" class="flex items-center justify-between gap-2 px-3 py-2 bg-[var(--surface-2)] border-b border-[var(--line)]">
      <slot name="header" />
    </div>
    <slot />
  </div>
</template>
