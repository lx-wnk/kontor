<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import AuditLogTab from '@/components/AuditLogTab.vue'
import { useUser } from '@/composables/useUser'
import { groupVisible } from '../sections'
import SettingsGroup from './SettingsGroup.vue'

// Declared so the page's listeners do not fall through a multi-root component.
defineEmits<{ close: [], goto: [group: string] }>()

const ApiKeysPanel = defineAsyncComponent(() => import('../components/ApiKeysPanel.vue'))
const GrantSettings = defineAsyncComponent(() => import('../components/GrantSettings.vue'))
const PermissionPresetsPanel = defineAsyncComponent(() => import('../components/PermissionPresetsPanel.vue'))
const RemoteSettings = defineAsyncComponent(() => import('../components/RemoteSettings.vue'))
const UserSettings = defineAsyncComponent(() => import('../components/UserSettings.vue'))

const { authEnabled } = useUser()
</script>

<template>
  <SettingsGroup title="MCP keys">
    <ApiKeysPanel />
  </SettingsGroup>
  <SettingsGroup title="Grants">
    <GrantSettings />
    <details class="set-disc">
      <summary>Audit log</summary>
      <AuditLogTab :limit="100" hide-title />
    </details>
  </SettingsGroup>
  <SettingsGroup title="Saved permissions">
    <PermissionPresetsPanel />
  </SettingsGroup>
  <SettingsGroup v-if="groupVisible('Users', authEnabled)" title="Users">
    <UserSettings />
  </SettingsGroup>
  <SettingsGroup v-if="groupVisible('Remotes', authEnabled)" title="Remotes">
    <RemoteSettings />
  </SettingsGroup>
</template>
