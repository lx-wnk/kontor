<script setup lang="ts">
import { computed } from 'vue'
import { splitMatches } from '@/utils/textMatch'

// A component of its own, so that typing in the dialog around it does not split every message again.
const props = defineProps<{ text: string, find: string }>()
const parts = computed(() => splitMatches(props.text, props.find))
</script>

<template>
  <component :is="n % 2 ? 'mark' : 'span'" v-for="(part, n) in parts" :key="n">
    {{ part }}
  </component>
</template>
