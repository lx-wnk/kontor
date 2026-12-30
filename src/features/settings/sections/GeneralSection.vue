<script setup lang="ts">
import { defineAsyncComponent } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { useOnboarding } from '@/composables/useOnboarding'
import { useTheme } from '@/composables/useTheme'
import { PALETTES, themeId } from '@/utils/themes'
import SettingsGroup from './SettingsGroup.vue'

const emit = defineEmits<{ close: [], goto: [group: string] }>()
const NotificationSettings = defineAsyncComponent(() => import('../components/NotificationSettings.vue'))
const OwnTilesSettings = defineAsyncComponent(() => import('../components/OwnTilesSettings.vue'))
const SettingChanges = defineAsyncComponent(() => import('../components/SettingChanges.vue'))
const UpdateSettings = defineAsyncComponent(() => import('../components/UpdateSettings.vue'))

const { preference, theme, palette, setTheme, setPalette } = useTheme()
const { show: showOnboarding } = useOnboarding()

const MODE_CARDS = [{ id: 'light', label: 'Light' }, { id: 'dark', label: 'Dark' }, { id: 'system', label: 'System' }] as const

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
          <span :data-theme="themeId(palette, 'light')"><i class="pv-side" /><i class="pv-l1" /></span>
          <span :data-theme="themeId(palette, 'dark')"><i class="pv-l1" /><i class="pv-chip" /></span>
        </span>
        <span v-else class="theme-prev" :data-theme="themeId(palette, m.id)" aria-hidden="true"><i class="pv-side" /><i class="pv-l1" /><i class="pv-l2" /><i class="pv-chip" /></span>
        <span class="theme-card__label">{{ m.label }}<span v-if="preference === m.id" class="theme-card__check" aria-hidden="true">✓</span></span>
      </button>
    </div>
    <span id="set-palette-l" class="k-field__label">Palette</span>
    <div class="theme-cards theme-cards--4" role="radiogroup" aria-labelledby="set-palette-l" data-testid="settings-palette">
      <button
        v-for="p in PALETTES"
        :key="p.id"
        type="button"
        class="theme-card"
        role="radio"
        :aria-checked="palette === p.id"
        :data-testid="`settings-palette-${p.id}`"
        @click="setPalette(p.id)"
      >
        <span class="theme-prev" :data-theme="themeId(p.id, theme)" aria-hidden="true"><i class="pv-side" /><i class="pv-l1" /><i class="pv-l2" /><i class="pv-chip" /></span>
        <span class="theme-card__label">{{ p.label }}<span v-if="palette === p.id" class="theme-card__check" aria-hidden="true">✓</span></span>
      </button>
    </div>
    <span class="k-field__hint">
      Applies immediately. System follows your operating system; <kbd class="k-kbd">Shift+D</kbd> toggles dark and light anywhere.
    </span>
  </SettingsGroup>

  <SettingsGroup title="Notifications">
    <NotificationSettings />
  </SettingsGroup>

  <SettingsGroup title="Updates">
    <UpdateSettings />
  </SettingsGroup>

  <SettingsGroup title="Session changes">
    <SettingChanges />
  </SettingsGroup>

  <SettingsGroup title="Own tiles">
    <OwnTilesSettings />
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
