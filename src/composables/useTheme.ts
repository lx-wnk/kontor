import type { PaletteId } from '../utils/themes'
import { computed, ref, watch } from 'vue'
import { isPaletteId, themeId } from '../utils/themes'

export type ThemePreference = 'dark' | 'light' | 'system'
export type Theme = 'dark' | 'light'

const preference = ref<ThemePreference>('system')
const palette = ref<PaletteId>('kontor')
const theme = ref<Theme>('dark')
let initialized = false

function prefersLight(): boolean {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    && window.matchMedia('(prefers-color-scheme: light)').matches
}

function resolveTheme(pref: ThemePreference): Theme {
  if (pref === 'system')
    return prefersLight() ? 'light' : 'dark'
  return pref
}

// data-theme drives the tokens; .dark stays in sync for the `dark:` variants and canvas readers.
function applyTheme() {
  const el = document.documentElement
  el.dataset.theme = themeId(palette.value, theme.value)
  el.classList.toggle('dark', theme.value === 'dark')
}

function initTheme() {
  if (initialized)
    return
  initialized = true

  const stored = (typeof localStorage !== 'undefined' ? localStorage.getItem('agent-theme') : null) as ThemePreference | null
  preference.value = stored === 'light' || stored === 'dark' || stored === 'system'
    ? stored
    : 'system'
  const storedPalette = typeof localStorage !== 'undefined' ? localStorage.getItem('agent-palette') : null
  palette.value = isPaletteId(storedPalette) ? storedPalette : 'kontor'
  theme.value = resolveTheme(preference.value)
  applyTheme()

  // Respond to OS preference changes while in system mode
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    window.matchMedia('(prefers-color-scheme: light)').addEventListener('change', () => {
      if (preference.value === 'system') {
        theme.value = resolveTheme('system')
        applyTheme()
      }
    })
  }

  watch(preference, (pref) => {
    theme.value = resolveTheme(pref)
    applyTheme()
    if (typeof localStorage !== 'undefined')
      localStorage.setItem('agent-theme', pref)
  })

  watch(palette, (p) => {
    applyTheme()
    if (typeof localStorage !== 'undefined')
      localStorage.setItem('agent-palette', p)
  })
}

export function useTheme() {
  initTheme()

  function setTheme(pref: ThemePreference) {
    preference.value = pref
  }

  function setPalette(p: PaletteId) {
    palette.value = p
  }

  function toggleTheme() {
    preference.value = preference.value === 'dark' ? 'light' : 'dark'
  }

  return { theme, preference, palette: computed(() => palette.value), setTheme, setPalette, toggleTheme }
}
