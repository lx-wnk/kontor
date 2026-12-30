<script setup lang="ts">
import type { ApplicationView } from '@/features/settings/composables/useApplications'
import { onMounted } from 'vue'
import { useProjects } from '@/composables/useProjects'
import { useSpawners } from '@/composables/useSpawners'
import { useApplications } from '@/features/settings/composables/useApplications'
import { staleProjectLabel, staleSpawnerLabel } from '@/utils/spawnerLabel'

defineProps<{
  hint: string
  disabled?: boolean
}>()

/** Resource ids of the ticked applications. */
const selected = defineModel<string[]>({ required: true })

const { applications, fetchApplications } = useApplications()
const { spawners } = useSpawners()
const { projects } = useProjects()
onMounted(fetchApplications)

function limitLine(app: ApplicationView) {
  const names = [
    ...app.allowedSpawners.map(id => spawners.value.find(s => s.id === id)?.name ?? staleSpawnerLabel(id)),
    ...app.allowedProjects.map(id => projects.value.find(p => p.id === id)?.name ?? staleProjectLabel(id)),
  ]
  return `Limited to: ${names.join(', ')}`
}
</script>

<template>
  <fieldset v-if="applications.length" data-testid="application-picker" class="flex flex-col gap-1">
    <legend class="text-sm font-medium text-fg">
      Applications
    </legend>
    <p class="text-xs text-fg-mute">
      {{ hint }}
    </p>
    <slot />
    <div v-for="app in applications" :key="app.resourceId" class="flex flex-col">
      <label class="flex items-center gap-2 text-sm">
        <input
          v-model="selected"
          type="checkbox"
          :value="app.resourceId"
          :disabled="disabled || app.attachAll"
          :data-testid="`application-${app.resourceId}`"
        >
        {{ app.serverName }}
        <span v-if="app.attachAll" class="text-xs text-fg-mute">attached to every run</span>
      </label>
      <span
        v-if="app.allowedSpawners.length || app.allowedProjects.length"
        class="text-xs text-fg-mute"
        :data-testid="`application-limit-${app.resourceId}`"
      >{{ limitLine(app) }}</span>
    </div>
  </fieldset>
</template>
