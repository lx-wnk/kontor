<script setup lang="ts">
// Renderless and loaded lazily by App.vue, so the Fleet and GitHub count
// composables stay out of the entry chunk (size budget). Mounted only after
// auth: the first useGitHubFresh call fetches the GitHub summary.
import { watchEffect } from 'vue'
import { useFleetCounts } from '@/features/fleet'
import { useGitHubFresh } from '@/features/github'

const emit = defineEmits<{ counts: [fleetTotal: number, githubFresh: number] }>()
const { total } = useFleetCounts()
const { fresh } = useGitHubFresh()
watchEffect(() => emit('counts', total.value, fresh.value))
</script>

<template>
  <span hidden />
</template>
