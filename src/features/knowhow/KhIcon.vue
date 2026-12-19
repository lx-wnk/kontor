<script setup lang="ts">
import type { IconName } from './icons'
import { ICONS } from './icons'

defineProps<{ name: IconName }>()
</script>

<template>
  <svg class="k-icon" viewBox="0 0 24 24" aria-hidden="true"><path v-for="d in ICONS[name]" :key="d" :d="d" /></svg>
</template>
