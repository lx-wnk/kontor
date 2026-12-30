<script setup lang="ts">
import type { AgentStage } from '@/utils/stageLabels'
import { computed } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import AppSelect from '@/components/ui/AppSelect.vue'
import { useSpawners } from '@/composables/useSpawners'
import { shortModel } from '@/utils/format'
import { AVAILABLE_MODELS, newerModel } from '@/utils/models'
import { AGENT_STAGE_LABELS, AGENT_STAGES } from '@/utils/stageLabels'

// Spawner and model per stage, for all projects or for one. Edits the maps it is given.
const props = defineProps<{ idPrefix: string, inheritSpawner: string, inheritModel: string }>()
const models = defineModel<Record<AgentStage, string>>('models', { required: true })
const stageSpawners = defineModel<Record<AgentStage, string>>('spawners', { required: true })

const { spawners } = useSpawners()
const spawnerOptions = computed(() => [
  { value: '', label: props.inheritSpawner },
  ...spawners.value.map(s => ({ value: s.id, label: `${s.name}${s.builtIn ? ' (built-in)' : ''}` })),
])
const modelOptions = computed(() => [
  { value: '', label: props.inheritModel },
  ...AVAILABLE_MODELS.map(model => ({ value: model, label: shortModel(model) })),
])

const outdated = computed(() => AGENT_STAGES.filter(stage => newerModel(models.value[stage] ?? '')))

function useNewest(stages: readonly AgentStage[]) {
  const next = { ...models.value }
  for (const stage of stages)
    next[stage] = newerModel(next[stage] ?? '') ?? next[stage]
  models.value = next
}
</script>

<template>
  <div class="flex flex-col gap-3">
    <div class="grid grid-cols-[minmax(0,1fr)] sm:grid-cols-[7rem_minmax(0,1fr)_minmax(0,1fr)] gap-x-3 gap-y-2 items-center">
      <span class="max-sm:hidden" />
      <span class="k-field__label max-sm:hidden">Spawner</span>
      <span class="k-field__label max-sm:hidden">Model</span>
      <template v-for="stage in AGENT_STAGES" :key="stage">
        <span class="text-sm text-fg max-sm:mt-2 max-sm:font-medium">{{ AGENT_STAGE_LABELS[stage] }}</span>
        <AppSelect
          :id="`${idPrefix}-spawner-${stage}`"
          :model-value="stageSpawners[stage] ?? ''"
          :options="spawnerOptions"
          :aria-label="`${AGENT_STAGE_LABELS[stage]}: spawner`"
          class="w-full"
          @update:model-value="stageSpawners = { ...stageSpawners, [stage]: String($event) }"
        />
        <div class="flex items-center gap-2 min-w-0">
          <AppSelect
            :id="`${idPrefix}-model-${stage}`"
            :model-value="models[stage] ?? ''"
            :options="modelOptions"
            :aria-label="`${AGENT_STAGE_LABELS[stage]}: model`"
            class="flex-1 min-w-0"
            @update:model-value="models = { ...models, [stage]: String($event) }"
          />
          <AppButton
            v-if="newerModel(models[stage] ?? '')"
            variant="secondary"
            size="sm"
            :data-testid="`${idPrefix}-newest-${stage}`"
            :aria-label="`${AGENT_STAGE_LABELS[stage]}: use ${shortModel(newerModel(models[stage] ?? ''))}`"
            @click="useNewest([stage])"
          >
            Use {{ shortModel(newerModel(models[stage] ?? '')) }}
          </AppButton>
        </div>
      </template>
    </div>
    <AppButton
      v-if="outdated.length > 1"
      variant="secondary"
      size="sm"
      class="self-start"
      :data-testid="`${idPrefix}-newest-all`"
      @click="useNewest(outdated)"
    >
      Use the newest model of each series ({{ outdated.length }} stages)
    </AppButton>
  </div>
</template>
