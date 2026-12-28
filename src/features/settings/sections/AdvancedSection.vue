<script setup lang="ts">
import { computed, defineAsyncComponent, inject, onMounted } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { useHistoryImport } from '@/composables/useHistoryImport'
import { toast } from '@/composables/useToast'
import { errorMessage } from '@/utils/errorMessage'
import { parseBool } from '@/utils/parseBool'
import { useSettings } from '../composables/useSettings'
import { CURRENT_GROUP, groupId, SECTIONS } from '../sections'
import { PREVIEW_FEATURES_KEY, SETTING_LABELS } from '../settingLabels'
import SettingsGroup from './SettingsGroup.vue'

// Declared so the page's listeners do not fall through a multi-root component.
defineEmits<{ close: [], goto: [group: string] }>()

const AppSettings = defineAsyncComponent(() => import('../components/AppSettings.vue'))

const { items, refetch, update } = useSettings()
const { isImporting, importStatus, start: startImport } = useHistoryImport()
const label = SETTING_LABELS[PREVIEW_FEATURES_KEY]

const previewOn = () => parseBool(items.value.find(i => i.key === PREVIEW_FEATURES_KEY)?.value)

async function togglePreview() {
  try {
    await update(PREVIEW_FEATURES_KEY, String(!previewOn()))
  }
  catch (e) {
    toast.error(errorMessage(e, 'Failed to save setting'))
  }
}

// This section stays mounted while another one shows.
const current = inject(CURRENT_GROUP, undefined)
const shown = computed(() => !current || SECTIONS.find(s => s.id === 'advanced')!.groups.some(g => groupId(g) === current.value))

onMounted(refetch)
</script>

<template>
  <div v-if="shown" class="k-notice k-notice--info">
    <span>These settings are for troubleshooting. A wrong value can stop Kontor from starting; some apply only after a restart.</span>
  </div>
  <SettingsGroup title="Preview features">
    <div class="set-row">
      <div class="set-row__text">
        <span id="set-preview-l" class="k-field__label">{{ label.label }}</span>
        <span class="k-field__hint">{{ label.help }}</span>
      </div>
      <button
        type="button"
        class="k-toggle"
        role="switch"
        :aria-checked="previewOn()"
        aria-labelledby="set-preview-l"
        data-testid="settings-preview-toggle"
        @click="togglePreview"
      />
    </div>
  </SettingsGroup>
  <SettingsGroup title="Server">
    <AppSettings part="server" />
    <div class="set-row">
      <div class="set-row__text">
        <span class="k-field__label">Import session history</span>
        <span class="k-field__hint" aria-live="polite">{{ importStatus || 'Scan older Claude Code logs into History and Insights.' }}</span>
      </div>
      <AppButton size="sm" variant="secondary" :disabled="isImporting" @click="startImport">
        Import Session History
      </AppButton>
    </div>
  </SettingsGroup>
  <SettingsGroup title="Raw keys">
    <AppSettings part="raw" />
  </SettingsGroup>
</template>
