<script setup lang="ts">
defineProps<{ machine: string }>()
</script>

<template>
  <span
    :title="`Machine: ${machine}`"
    class="inline-block text-[0.5625rem] font-semibold text-info-text border border-accent rounded px-1 max-w-[100px] overflow-hidden text-ellipsis whitespace-nowrap align-middle"
  >
    {{ machine }}
  </span>
</template>
