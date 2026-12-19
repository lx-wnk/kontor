<script setup lang="ts">
import type { AgentGroup, AgentSort } from '@/utils/agentGroup'
import { computed } from 'vue'
import ToolbarPopover from '@/components/shell/ToolbarPopover.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { AGENT_SORT_OPTIONS, agentGroupOptions } from '@/utils/agentGroup'

const props = defineProps<{
  query: string
  spawner: string
  project: string
  sortBy: AgentSort
  groupBy: AgentGroup
  projectOptions: Array<{ value: string, label: string }>
  spawnerOptions: Array<{ value: string, label: string }>
  total: number
  shown: number
  showArchived: boolean
  refreshing: boolean
}>()

defineEmits<{
  'update:query': [value: string]
  'update:spawner': [value: string]
  'update:project': [value: string]
  'update:sortBy': [value: AgentSort]
  'update:groupBy': [value: AgentGroup]
  'update:showArchived': [value: boolean]
  'refresh': []
  'newCloud': []
  'importLink': []
}>()

const groupOptions = computed(() => agentGroupOptions(props.spawner))
// A spawner filter is only offerable once spawners exist; with none configured
// the select would be a dead control listing "All spawners" alone.
const hasSpawners = computed(() => props.spawnerOptions.length > 1)
const activeFilters = computed(() => Number(props.project !== 'all') + Number(props.spawner !== 'all'))
</script>

<template>
  <div class="fleet-bar" data-testid="fleet-toolbar">
    <input
      :value="query"
      type="search"
      class="k-input"
      style="width: 220px"
      aria-label="Search sessions"
      placeholder="Search sessions"
      autocomplete="off"
      data-testid="toolbar-search"
      @input="$emit('update:query', ($event.target as HTMLInputElement).value)"
    >

    <ToolbarPopover label="View options" :badge="activeFilters" :active="activeFilters > 0" data-testid="fleet-view-options">
      <div class="flex flex-col gap-3">
        <label class="flex flex-col gap-1 label text-fg-mute">
          Sort
          <AppSelect :model-value="sortBy" :options="AGENT_SORT_OPTIONS" size="compact" aria-label="Sort sessions" data-testid="select-sort" @update:model-value="$emit('update:sortBy', $event)" />
        </label>
        <label class="flex flex-col gap-1 label text-fg-mute">
          Group
          <AppSelect :model-value="groupBy" :options="groupOptions" size="compact" aria-label="Group sessions" data-testid="select-group" @update:model-value="$emit('update:groupBy', $event)" />
        </label>
        <label class="flex flex-col gap-1 label text-fg-mute">
          Project
          <AppSelect :model-value="project" :options="projectOptions" size="compact" aria-label="Filter by project" data-testid="select-project" @update:model-value="$emit('update:project', $event)" />
        </label>
        <label v-if="hasSpawners" class="flex flex-col gap-1 label text-fg-mute">
          Spawner
          <AppSelect :model-value="spawner" :options="spawnerOptions" size="compact" aria-label="Filter by spawner" data-testid="select-spawner" @update:model-value="$emit('update:spawner', $event)" />
        </label>
      </div>
    </ToolbarPopover>

    <span class="small text-fg-mute" role="status" data-testid="agent-count">
      <b class="font-semibold text-fg-soft">{{ shown }}</b><template v-if="shown !== total"> of {{ total }}</template>
      sessions
    </span>

    <span class="flex-1" />

    <label class="small flex items-center gap-2 text-fg-mute">
      <input type="checkbox" :checked="showArchived" data-testid="cloud-show-archived" @change="$emit('update:showArchived', ($event.target as HTMLInputElement).checked)">
      Show archived
    </label>
    <button type="button" class="k-btn k-btn--ghost k-btn--sm" :disabled="refreshing" data-testid="cloud-refresh" @click="$emit('refresh')">
      {{ refreshing ? 'Refreshing…' : 'Refresh' }}
    </button>
    <button type="button" class="k-btn k-btn--secondary k-btn--sm" data-testid="fleet-new-cloud" @click="$emit('newCloud')">
      New cloud session
    </button>
    <button type="button" class="k-btn k-btn--ghost k-btn--sm" data-testid="fleet-import-link" @click="$emit('importLink')">
      Import by link
    </button>
  </div>
</template>
