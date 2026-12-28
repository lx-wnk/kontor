<script setup lang="ts">
import type { FleetRow } from './fleetRows'
import type { IconName } from '@/components/ui/icons'
import AppIcon from '@/components/ui/AppIcon.vue'

defineProps<{ row: FleetRow, showProject?: boolean }>()

const PLACE_ICON: Record<FleetRow['kind'], IconName> = { mac: 'laptop', machine: 'laptop', remote: 'radio', cloud: 'cloud' }
</script>

<template>
  <span class="k-pill" :class="row.kind === 'remote' || row.kind === 'cloud' ? 'k-pill--info' : 'k-pill--plain'" data-testid="fleet-place">
    <AppIcon :name="PLACE_ICON[row.kind]" class="fleet-badge-icon" />{{ row.place }}
  </span>
  <span v-if="row.offline" class="k-pill k-pill--idle" data-testid="fleet-offline">Offline</span>
  <span v-if="row.spawnerName" class="k-pill k-pill--plain fleet-spawner" title="Spawner" data-testid="fleet-spawner">{{ row.spawnerName }}</span>
  <span v-if="showProject && row.title" class="k-pill k-pill--plain" title="Project" data-testid="fleet-project">
    <AppIcon name="folder" class="fleet-badge-icon" />{{ row.project }}
  </span>
</template>
