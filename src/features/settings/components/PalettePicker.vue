<script setup lang="ts">
import type { Theme } from '@/composables/useTheme'
import type { CustomPalette } from '@/utils/palettes'
import type { PaletteId } from '@/utils/themes'
import { computed, defineAsyncComponent, ref } from 'vue'
import AppIcon from '@/components/ui/AppIcon.vue'
import { useTheme } from '@/composables/useTheme'
import { DEV_PALETTES } from '@/utils/palettes'
import { PALETTES, themeId } from '@/utils/themes'

const PaletteDialog = defineAsyncComponent(() => import('./PaletteDialog.vue'))

const { theme, palettes, customPalettes, setPalette, hasMode, tokensOf, paletteColors, savePalette, deletePalette } = useTheme()

const SCOPES = [{ id: 'both', label: 'Light and dark' }, { id: 'light', label: 'Only light' }, { id: 'dark', label: 'Only dark' }] as const

interface Card { id: PaletteId, label: string }
const groups = computed<{ id: string, label: string, cards: readonly Card[] }[]>(() => [
  { id: 'kontor', label: 'Kontor', cards: PALETTES.filter(p => !DEV_PALETTES.some(d => d.id === p.id)) },
  { id: 'editor', label: 'From code editors', cards: [...DEV_PALETTES].sort((a, b) => a.label.localeCompare(b.label)) },
  { id: 'own', label: 'Your own', cards: customPalettes.value },
])

// Whoever has two palettes starts with the visible one, so that a click does not replace both.
const scope = ref<'both' | Theme>(palettes.light === palettes.dark ? 'both' : theme.value)
const mode = computed<Theme | undefined>(() => scope.value === 'both' ? undefined : scope.value)
const current = computed(() => palettes[mode.value ?? theme.value])

function usedIn(id: PaletteId): 'both' | Theme | undefined {
  if (palettes.light === id)
    return palettes.dark === id ? 'both' : 'light'
  return palettes.dark === id ? 'dark' : undefined
}
const USED = { both: { icon: 'check', text: 'Used' }, light: { icon: 'sun', text: 'Used in light mode' }, dark: { icon: 'moon', text: 'Used in dark mode' } } as const

const isChosen = (id: PaletteId) => mode.value ? palettes[mode.value] === id : usedIn(id) === 'both'
const shownModes = computed<readonly Theme[]>(() => mode.value ? [mode.value] : ['light', 'dark'])

const dialog = ref<{ palette: CustomPalette, editing: boolean } | null>(null)
const currentLabel = computed(() => [...PALETTES, ...customPalettes.value].find(p => p.id === current.value)!.label)

function newPalette() {
  dialog.value = { editing: false, palette: { id: `custom-${Date.now().toString(36)}`, label: `My ${currentLabel.value}`, ...paletteColors(current.value) } }
}

function onSave(p: CustomPalette) {
  savePalette(p)
  if (!dialog.value?.editing)
    setPalette(p.id, mode.value)
  dialog.value = null
}

function onDelete(id: CustomPalette['id']) {
  deletePalette(id)
  dialog.value = null
}
</script>

<template>
  <div class="flex flex-wrap items-center justify-between gap-2">
    <span id="set-palette-l" class="k-field__label">Palette</span>
    <div class="flex flex-wrap gap-1" role="group" aria-label="Choose the palette for">
      <button v-for="s in SCOPES" :key="s.id" type="button" class="k-chip" :aria-pressed="scope === s.id" :data-testid="`settings-palette-scope-${s.id}`" @click="scope = s.id">
        <AppIcon v-if="s.id !== 'both'" :name="s.id === 'light' ? 'sun' : 'moon'" /> {{ s.label }}
      </button>
    </div>
  </div>
  <div class="flex flex-col gap-4" role="radiogroup" aria-labelledby="set-palette-l" data-testid="settings-palette">
    <section v-for="g in groups" :key="g.id" class="flex flex-col gap-2">
      <span class="k-field__hint">{{ g.label }}</span>
      <div class="pal-grid">
        <div v-for="p in g.cards" :key="p.id" class="pal-item" :class="{ 'pal-item--own': g.id === 'own' }">
          <button
            type="button"
            class="pal-card"
            :class="{ 'pal-card--used': usedIn(p.id) }"
            role="radio"
            :aria-checked="isChosen(p.id)"
            :disabled="mode && !hasMode(p.id, mode)"
            :data-testid="`settings-palette-${p.id}`"
            @click="setPalette(p.id, mode)"
          >
            <span class="pal-prev" aria-hidden="true">
              <template v-for="m in shownModes" :key="m">
                <span v-if="hasMode(p.id, m)" class="pal-half" :data-theme="themeId(p.id, m)" :style="tokensOf(p.id, m)"><b>Aa</b><i /><i /><i /><i /></span>
                <span v-else class="pal-half pal-half--none">Dark only</span>
              </template>
            </span>
            <span class="pal-label">
              <span class="truncate">{{ p.label }}</span>
              <span v-if="!hasMode(p.id, 'light')" class="sr-only">Dark only</span>
              <span v-if="usedIn(p.id)" class="pal-used" :title="USED[usedIn(p.id)!].text"><AppIcon :name="USED[usedIn(p.id)!].icon" /><span class="sr-only">{{ USED[usedIn(p.id)!].text }}</span></span>
            </span>
          </button>
          <button v-if="g.id === 'own'" type="button" class="pal-edit k-btn k-btn--ghost k-btn--icon k-btn--sm" :aria-label="`Edit ${p.label}`" :data-testid="`settings-palette-edit-${p.id}`" @click="dialog = { palette: customPalettes.find(c => c.id === p.id)!, editing: true }">
            <AppIcon name="pencil" />
          </button>
        </div>
        <button v-if="g.id === 'own'" type="button" class="pal-card pal-card--new" data-testid="settings-palette-new" @click="newPalette">
          <span class="flex items-center gap-2 font-medium"><AppIcon name="plus" /> New palette</span>
          <span class="k-field__hint">Starts from {{ currentLabel }}</span>
        </button>
      </div>
    </section>
  </div>
  <PaletteDialog
    v-if="dialog"
    :palette="dialog.palette"
    :editing="dialog.editing"
    @close="dialog = null"
    @save="onSave"
    @delete="onDelete(dialog.palette.id)"
  />
</template>

<style scoped>
.pal-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(132px, 1fr)); gap: var(--space-8); }
.pal-item { position: relative; min-width: 0; }
.pal-card { display: flex; flex-direction: column; width: 100%; height: 100%; overflow: hidden; border: 1px solid var(--line-strong); border-radius: var(--radius-md); background: var(--surface-1); color: var(--ink); font: inherit; text-align: left; cursor: pointer; }
.pal-card:hover { background: var(--surface-2); }
.pal-card:disabled { opacity: 0.45; cursor: not-allowed; }
.pal-card--used { border-color: var(--brick); }
.pal-card[aria-checked="true"] { border-color: var(--brick); box-shadow: 0 0 0 1px var(--brick); background: var(--surface-2); }
.pal-card--new { justify-content: center; gap: var(--space-4); min-height: 72px; padding: var(--space-8); border-style: dashed; background: transparent; }
.pal-prev { display: flex; height: 36px; border-bottom: 1px solid var(--line); }
.pal-half { flex: 1; display: flex; align-items: center; gap: 3px; min-width: 0; padding: 0 var(--space-8); background: var(--bg); color: var(--ink); }
.pal-half b { margin-right: auto; font-size: 0.75rem; font-weight: 600; }
.pal-half i { width: 7px; height: 7px; border-radius: var(--radius-full); background: var(--brick); }
.pal-half i:nth-of-type(2) { background: var(--patina); }
.pal-half i:nth-of-type(3) { background: var(--signal-fill); }
.pal-half i:nth-of-type(4) { background: var(--danger); }
.pal-label { display: flex; align-items: center; gap: var(--space-8); min-width: 0; padding: var(--space-8); font-size: 0.8125rem; font-weight: 500; }
.pal-used { display: inline-flex; margin-left: auto; color: var(--brick); }
.pal-half--none { justify-content: center; background: var(--surface-2); color: var(--ink-mute); font-size: 0.6875rem; white-space: nowrap; }
.pal-item--own .pal-label { padding-right: 40px; }
.pal-edit { position: absolute; bottom: 6px; right: 6px; }
</style>
