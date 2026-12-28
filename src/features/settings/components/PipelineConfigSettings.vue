<script setup lang="ts">
import type { PipelineConfig } from '@/features/pipeline'
import type { AgentStage } from '@/utils/stageLabels'
import { computed, onMounted, ref, watch } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { toast } from '@/composables/useToast'
import { usePipelineConfig } from '@/features/pipeline'
import StageSettings from './StageSettings.vue'

const { config, loading, error, fetchConfig, saveConfig } = usePipelineConfig()

onMounted(() => {
  void fetchConfig()
})

// Local draft — only written back on save
const draft = ref<PipelineConfig | null>(null)

const effectiveConfig = computed(() => draft.value ?? config.value)

// Sync draft when config first arrives
watch(config, (val) => {
  if (val && !draft.value)
    draft.value = JSON.parse(JSON.stringify(val)) as PipelineConfig
}, { immediate: true })

// Surface load/save failures as toasts; the view shows empty/loading state instead.
watch(error, (msg) => {
  if (msg)
    toast.error(msg)
})

async function handleSave() {
  if (!draft.value)
    return
  // Only what changed: a saved model is fixed, an unsaved one moves with new releases.
  const stageModels = Object.fromEntries(
    Object.entries(draft.value.stageModels).filter(([stage, model]) => model !== config.value?.stageModels[stage as AgentStage]),
  )
  await saveConfig({
    maxParallelOrchestrators: draft.value.maxParallelOrchestrators,
    stageTimeoutSeconds: draft.value.stageTimeoutSeconds,
    stageModels,
    stageSpawners: { ...draft.value.stageSpawners },
  })
  if (!error.value) {
    draft.value = JSON.parse(JSON.stringify(config.value)) as PipelineConfig
    toast.success('Pipeline defaults saved.')
  }
}
</script>

<template>
  <div class="flex flex-col gap-6">
    <div>
      <h3 class="text-[1.0625rem] font-bold text-fg mb-1">
        Pipeline Configuration
      </h3>
      <p class="text-xs text-fg-mute">
        Global pipeline settings. Changes take effect for newly started stage runs.
      </p>
    </div>

    <div v-if="loading && !effectiveConfig" class="text-sm text-fg-mute py-8 text-center">
      Loading…
    </div>

    <template v-else-if="effectiveConfig">
      <!-- Parallelism + timeout -->
      <div class="border border-line rounded-lg p-4 flex flex-col gap-4">
        <h4 class="text-sm font-semibold text-fg">
          Runner Settings
        </h4>

        <div class="grid grid-cols-2 gap-4">
          <div>
            <label
              class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1"
              for="pc-parallel"
            >
              Max Parallel Orchestrators
            </label>
            <input
              id="pc-parallel"
              v-model.number="effectiveConfig.maxParallelOrchestrators"
              type="number"
              min="1"
              max="20"
              class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus:outline-none focus:border-accent"
            >
            <p class="text-[0.6875rem] text-fg-mute mt-0.5">
              Concurrent agent-driven stage slots (1–20).
            </p>
          </div>

          <div>
            <label
              class="block text-[0.625rem] font-semibold uppercase tracking-wider text-fg-mute mb-1"
              for="pc-timeout"
            >
              Stage Timeout (seconds)
            </label>
            <input
              id="pc-timeout"
              v-model.number="effectiveConfig.stageTimeoutSeconds"
              type="number"
              min="0"
              class="w-full bg-card border border-line rounded px-2.5 py-1.5 text-sm text-fg focus:outline-none focus:border-accent"
            >
            <p class="text-[0.6875rem] text-fg-mute mt-0.5">
              SIGTERM is sent after this many seconds. Set to 0 to disable.
            </p>
          </div>
        </div>
      </div>

      <!-- Per-stage model + spawner pickers -->
      <div class="border border-line rounded-lg p-4 flex flex-col gap-4">
        <div>
          <h4 class="text-sm font-semibold text-fg mb-0.5">
            Per-Stage Settings
          </h4>
          <p class="text-[0.6875rem] text-fg-mute">
            Which spawner and model each stage uses. The model applies to Claude spawners. A model that you don't change moves on with new releases.
          </p>
        </div>

        <StageSettings
          v-model:models="effectiveConfig.stageModels"
          v-model:spawners="effectiveConfig.stageSpawners"
          id-prefix="pc"
          inherit-spawner="Automatic (task, project, default)"
          inherit-model="Default"
        />
      </div>

      <!-- Save bar -->
      <div class="flex items-center gap-3">
        <AppButton variant="primary" :disabled="loading" @click="handleSave">
          {{ loading ? 'Saving…' : 'Save Changes' }}
        </AppButton>
      </div>
    </template>
  </div>
</template>
