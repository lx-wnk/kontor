<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import SettingsGroup from './SettingsGroup.vue'

// Declared so the dialog shell's listeners do not fall through a multi-root component.
defineEmits<{ close: [], goto: [group: string] }>()

const SpawnerSettings = defineAsyncComponent(() => import('../components/SpawnerSettings.vue'))
const ProviderSettings = defineAsyncComponent(() => import('../components/ProviderSettings.vue'))
const ProjectSettings = defineAsyncComponent(() => import('../components/ProjectSettings.vue'))
const SystemPromptSettings = defineAsyncComponent(() => import('../components/SystemPromptSettings.vue'))
const PipelineConfigSettings = defineAsyncComponent(() => import('../components/PipelineConfigSettings.vue'))
</script>

<template>
  <SettingsGroup title="Spawners">
    <SpawnerSettings />
  </SettingsGroup>
  <SettingsGroup title="Also watch">
    <ProviderSettings />
  </SettingsGroup>
  <SettingsGroup title="Projects">
    <ProjectSettings />
  </SettingsGroup>
  <SettingsGroup title="System prompts">
    <SystemPromptSettings />
  </SettingsGroup>
  <SettingsGroup title="Pipeline defaults">
    <PipelineConfigSettings />
  </SettingsGroup>
</template>
