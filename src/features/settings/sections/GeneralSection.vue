<script setup lang="ts">
import type { Theme } from '@/composables/useTheme'
import type { CustomPalette } from '@/utils/palettes'
import type { PaletteId } from '@/utils/themes'
import { computed, defineAsyncComponent, ref } from 'vue'
import AppButton from '@/components/ui/AppButton.vue'
import { useOnboarding } from '@/composables/useOnboarding'
import { useTheme } from '@/composables/useTheme'
import { PALETTES, themeId } from '@/utils/themes'
import SettingsGroup from './SettingsGroup.vue'

const emit = defineEmits<{ close: [], goto: [group: string] }>()
const NotificationSettings = defineAsyncComponent(() => import('../components/NotificationSettings.vue'))
const PaletteDialog = defineAsyncComponent(() => import('../components/PaletteDialog.vue'))
const UpdateSettings = defineAsyncComponent(() => import('../components/UpdateSettings.vue'))

const { preference, theme, palette, palettes, customPalettes, setTheme, setPalette, hasMode, tokensOf, paletteColors, savePalette, deletePalette } = useTheme()
const { show: showOnboarding } = useOnboarding()

const MODE_CARDS = [{ id: 'light', label: 'Light' }, { id: 'dark', label: 'Dark' }, { id: 'system', label: 'System' }] as const

const allPalettes = computed(() => [...PALETTES, ...customPalettes.value])

// One choice for both modes, or one per mode. A theme without a light mode always leaves light to another.
const wantsSplit = ref(false)
const split = computed(() => wantsSplit.value || palettes.light !== palettes.dark)
interface PaletteGroup { id: string, label: string, mode?: Theme }
const groups = computed<PaletteGroup[]>(() => split.value
  ? [{ id: 'light', label: 'Light palette', mode: 'light' }, { id: 'dark', label: 'Dark palette', mode: 'dark' }]
  : [{ id: 'both', label: 'Palette' }])

function toggleSplit() {
  wantsSplit.value = !split.value
  if (!wantsSplit.value)
    setPalette(hasMode(palette.value, 'light') ? palette.value : palettes.light)
}

/** The mode a card shows its palette in. */
const shownMode = (id: PaletteId, mode?: Theme) => mode ?? (hasMode(id, theme.value) ? theme.value : 'dark')
const chosen = (mode?: Theme) => palettes[mode ?? theme.value]
const ownPalette = (mode?: Theme) => customPalettes.value.find(p => p.id === chosen(mode))

const dialog = ref<{ palette: CustomPalette, editing: boolean, mode?: Theme } | null>(null)

function newPalette(mode?: Theme) {
  const from = allPalettes.value.find(p => p.id === chosen(mode))!
  dialog.value = { editing: false, mode, palette: { id: `custom-${Date.now().toString(36)}`, label: `My ${from.label}`, ...paletteColors(from.id) } }
}

function onSave(p: CustomPalette) {
  savePalette(p)
  if (!dialog.value?.editing)
    setPalette(p.id, dialog.value?.mode)
  dialog.value = null
}

function onDelete(id: CustomPalette['id']) {
  deletePalette(id)
  dialog.value = null
}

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
        <span class="theme-card__label">{{ m.label }}<span v-if="preference === m.id" class="theme-card__check" aria-hidden="true">✓</span></span>
      </button>
    </div>
    <div class="set-row">
      <div class="set-row__text">
        <span id="set-split-l" class="k-field__label">Different palettes for light and dark</span>
        <span id="set-split-h" class="k-field__hint">A palette marked <em>Dark only</em> is used in dark mode; light mode keeps its own.</span>
      </div>
      <button type="button" class="k-toggle" role="switch" :aria-checked="split" aria-labelledby="set-split-l" aria-describedby="set-split-h" data-testid="settings-palette-split" @click="toggleSplit" />
    </div>
    <template v-for="g in groups" :key="g.id">
      <span :id="`set-palette-${g.id}-l`" class="k-field__label">{{ g.label }}</span>
      <div class="theme-cards theme-cards--4" role="radiogroup" :aria-labelledby="`set-palette-${g.id}-l`" :data-testid="g.mode ? `settings-palette-group-${g.mode}` : 'settings-palette'">
        <button
          v-for="p in allPalettes.filter(a => !g.mode || hasMode(a.id, g.mode))"
          :key="p.id"
          type="button"
          class="theme-card"
          role="radio"
          :aria-checked="chosen(g.mode) === p.id"
          :data-testid="`settings-palette-${g.mode ? `${g.mode}-` : ''}${p.id}`"
          @click="setPalette(p.id, g.mode)"
        >
          <span class="theme-prev" :data-theme="themeId(p.id, shownMode(p.id, g.mode))" :style="tokensOf(p.id, shownMode(p.id, g.mode))" aria-hidden="true"><i class="pv-side" /><i class="pv-l1" /><i class="pv-l2" /><i class="pv-chip" /></span>
          <span class="theme-card__label"><span>{{ p.label }}<span v-if="!hasMode(p.id, 'light')" class="k-field__hint block">Dark only</span></span><span v-if="chosen(g.mode) === p.id" class="theme-card__check" aria-hidden="true">✓</span></span>
        </button>
      </div>
      <div class="flex flex-wrap gap-2">
        <AppButton size="sm" :data-testid="g.mode ? `settings-palette-new-${g.mode}` : 'settings-palette-new'" @click="newPalette(g.mode)">
          New palette from this one
        </AppButton>
        <AppButton v-if="ownPalette(g.mode)" size="sm" variant="ghost" :data-testid="g.mode ? `settings-palette-edit-${g.mode}` : 'settings-palette-edit'" @click="dialog = { palette: ownPalette(g.mode)!, editing: true }">
          Edit {{ ownPalette(g.mode)?.label }}
        </AppButton>
      </div>
    </template>
    <PaletteDialog
      v-if="dialog"
      :palette="dialog.palette"
      :editing="dialog.editing"
      @close="dialog = null"
      @save="onSave"
      @delete="onDelete(dialog.palette.id)"
    />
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
