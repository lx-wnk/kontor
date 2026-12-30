<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import SettingsGroup from './SettingsGroup.vue'

const emit = defineEmits<{ close: [], goto: [group: string] }>()
const GitHubSettings = defineAsyncComponent(() => import('../components/GitHubSettings.vue'))
const HooksSettings = defineAsyncComponent(() => import('../components/HooksSettings.vue'))
const ObsidianSettings = defineAsyncComponent(() => import('../components/ObsidianSettings.vue'))
const CalendarSettings = defineAsyncComponent(() => import('../components/CalendarSettings.vue'))
const TrackerSettingsPanel = defineAsyncComponent(() => import('../components/TrackerSettingsPanel.vue'))
const JiraConnections = defineAsyncComponent(() => import('../components/JiraConnections.vue'))
const IntakeRules = defineAsyncComponent(() => import('../components/IntakeRules.vue'))
const PluginSettings = defineAsyncComponent(() => import('@/features/plugins').then(m => m.PluginSettings))
const ApplicationSettings = defineAsyncComponent(() => import('../components/ApplicationSettings.vue'))
const ResourceSettings = defineAsyncComponent(() => import('../components/ResourceSettings.vue'))
const MemorySettings = defineAsyncComponent(() => import('../components/MemorySettings.vue'))
</script>

<template>
  <SettingsGroup title="GitHub">
    <GitHubSettings />
  </SettingsGroup>
  <SettingsGroup title="Claude Code hooks">
    <HooksSettings />
  </SettingsGroup>
  <SettingsGroup title="Obsidian">
    <ObsidianSettings @open-grants="emit('goto', 'grants')" />
  </SettingsGroup>
  <SettingsGroup title="Calendar">
    <CalendarSettings />
  </SettingsGroup>
  <SettingsGroup title="Tracker">
    <TrackerSettingsPanel />
    <JiraConnections />
  </SettingsGroup>
  <SettingsGroup title="New tasks">
    <IntakeRules />
  </SettingsGroup>
  <SettingsGroup title="Plugins">
    <PluginSettings />
  </SettingsGroup>
  <SettingsGroup title="Applications">
    <ApplicationSettings />
    <ResourceSettings />
  </SettingsGroup>
  <SettingsGroup title="Memory">
    <MemorySettings />
  </SettingsGroup>
</template>
