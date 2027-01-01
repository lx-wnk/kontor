<script setup lang="ts">
import { computed, defineAsyncComponent } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { useOnboarding } from '@/composables/useOnboarding'
import { useTheme } from '@/composables/useTheme'
import { PALETTES, themeId } from '@/utils/themes'
import PalettePicker from '../components/PalettePicker.vue'
import SettingsGroup from './SettingsGroup.vue'

const emit = defineEmits<{ close: [], goto: [group: string] }>()
const NotificationSettings = defineAsyncComponent(() => import('../components/NotificationSettings.vue'))
const UpdateSettings = defineAsyncComponent(() => import('../components/UpdateSettings.vue'))

const { preference, palettes, customPalettes, setTheme, tokensOf } = useTheme()
const { show: showOnboarding } = useOnboarding()

const MODE_CARDS = [{ id: 'light', label: 'Light' }, { id: 'dark', label: 'Dark' }, { id: 'system', label: 'System' }] as const

const paletteLabel = computed(() => {
  const label = (id: string) => [...PALETTES, ...customPalettes.value].find(p => p.id === id)?.label
  return { light: label(palettes.light), dark: label(palettes.dark), system: 'Follows your computer' }
})

function runSetup() {
  showOnboarding()
  emit('close')
}
</script>

<template>
  <SettingsGroup title="Appearance">
    <span id="set-mode-l" class="k-field__label">Mode</span>
    <div class="theme-cards" role="radiogroup" aria-labelledby="set-mode-l" data-testid="settings-mode">
      <button
        v-for="m in MODE_CARDS"
        :key="m.id"
        type="button"
        class="theme-card"
        role="radio"
        :aria-checked="preference === m.id"
        :data-testid="`settings-mode-${m.id}`"
        @click="setTheme(m.id)"
      >
        <span v-if="m.id === 'system'" class="theme-prev theme-prev--split" aria-hidden="true">
          <span :data-theme="themeId(palettes.light, 'light')" :style="tokensOf(palettes.light, 'light')"><i class="pv-side" /><i class="pv-l1" /></span>
          <span :data-theme="themeId(palettes.dark, 'dark')" :style="tokensOf(palettes.dark, 'dark')"><i class="pv-l1" /><i class="pv-chip" /></span>
        </span>
        <span v-else class="theme-prev" :data-theme="themeId(palettes[m.id], m.id)" :style="tokensOf(palettes[m.id], m.id)" aria-hidden="true"><i class="pv-side" /><i class="pv-l1" /><i class="pv-l2" /><i class="pv-chip" /></span>
        <span class="theme-card__label"><span class="min-w-0">{{ m.label }}<span class="k-field__hint block truncate">{{ paletteLabel[m.id] }}</span></span><span v-if="preference === m.id" class="theme-card__check" aria-hidden="true">✓</span></span>
      </button>
    </div>
    <PalettePicker />
    <span class="k-field__hint">
      Applies immediately. <kbd class="k-kbd">Shift+D</kbd> toggles dark and light anywhere.
    </span>
  </SettingsGroup>

  <SettingsGroup title="Notifications">
    <NotificationSettings />
  </SettingsGroup>

  <SettingsGroup title="Updates">
    <UpdateSettings />
  </SettingsGroup>

  <SettingsGroup title="Setup">
    <div class="set-row">
      <div class="set-row__text">
        <span class="k-field__label">Setup wizard</span>
        <span class="k-field__hint">Check Claude Code, the dashboard connection and session control again.</span>
      </div>
      <AppButton size="sm" variant="secondary" data-testid="settings-run-setup" @click="runSetup">
        Re-run first-run setup
      </AppButton>
    </div>
  </SettingsGroup>
</template>
