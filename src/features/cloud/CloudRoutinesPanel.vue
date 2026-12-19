<script setup lang="ts">
import { computed, watch } from 'vue'
import { parseBool } from '@/utils/parseBool'
import { useSettings } from '../settings/composables/useSettings'
import { PREVIEW_FEATURES_KEY } from '../settings/settingLabels'
import CloudRoutinesSection from './CloudRoutinesSection.vue'

// Routines are a preview feature: the section shows only while the switch is on.
const { items: settingItems, loading: settingsLoading, error: settingsError, refetch: refetchSettings, savedCount } = useSettings()
const previewEnabled = computed(() => parseBool(settingItems.value.find(i => i.key === PREVIEW_FEATURES_KEY)?.value))
const showPreviewHint = computed(() => !settingsLoading.value && !settingsError.value && !previewEnabled.value)
void refetchSettings()
watch(savedCount, () => void refetchSettings())
</script>

<template>
  <CloudRoutinesSection v-if="previewEnabled" />
  <p v-else-if="showPreviewHint" class="text-fg-faint text-sm" data-testid="routines-preview-hint">
    Routines are a preview feature: Settings › Server › Preview features.
  </p>
</template>
