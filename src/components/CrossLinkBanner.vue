<script setup lang="ts">
defineProps<{
  label: string
  targetName: string
  buttonText?: string
}>()

const emit = defineEmits<{ click: [] }>()
</script>

<template>
  <div class="flex items-center justify-between flex-shrink-0 px-4 py-1.5 bg-info-soft border-b border-info-line">
    <span class="text-[0.6875rem] text-fg-mute">
      ⬡ {{ label }} <strong class="text-info-text">{{ targetName }}</strong>
    </span>
    <button
      class="bg-transparent border-none text-[0.6875rem] text-info-text cursor-pointer underline p-0 whitespace-nowrap hover:text-fg-soft"
      @click="emit('click')"
    >
      {{ buttonText ?? 'Open →' }}
    </button>
  </div>
</template>
