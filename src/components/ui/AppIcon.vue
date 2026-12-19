<script setup lang="ts">
import { ICONS } from './icons'

defineProps<{ name: string }>()
</script>

<template>
  <!-- The paths are the static constants in icons.ts, never user input. -->
  <svg class="k-icon" viewBox="0 0 24 24" aria-hidden="true" v-html="(ICONS as Record<string, string>)[name] ?? ''" />
</template>
