<script setup lang="ts">
import AppIcon from './AppIcon.vue'

withDefaults(defineProps<{
  title: string
  id?: string
  showClose?: boolean
}>(), { showClose: true })

const emit = defineEmits<{ close: [] }>()
</script>

<template>
  <header class="k-dialog__head !pb-4 border-b border-[var(--line)] shrink-0">
    <h2
      :id="id"
      class="k-dialog__title !flex-none whitespace-nowrap"
    >
      {{ title }}
    </h2>
    <slot />
    <button
      v-if="showClose"
      type="button"
      aria-label="Close"
      class="k-btn k-btn--ghost k-btn--icon ml-auto"
      @click="emit('close')"
    >
      <AppIcon name="x" />
    </button>
  </header>
</template>
