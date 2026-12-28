<script setup lang="ts">
import { ref } from 'vue'

// A closed section does not mount its content, so nothing is fetched for what nobody looks at.
const props = defineProps<{ title: string, open?: boolean }>()
const isOpen = ref(props.open ?? false)
</script>

<template>
  <details class="border-t border-line" :open="isOpen" @toggle="isOpen = ($event.target as HTMLDetailsElement).open">
    <summary class="cursor-pointer select-none py-3 text-[0.8125rem] font-semibold text-fg-soft hover:text-fg">
      {{ title }}
    </summary>
    <div v-if="isOpen" class="pb-4 [&>section]:p-0">
      <slot />
    </div>
  </details>
</template>
