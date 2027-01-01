import type { CustomPalette, Palette, PaletteColors } from '../utils/palettes'
import type { PaletteId } from '../utils/themes'
import { computed, ref, watch } from 'vue'
import { DEV_PALETTES, paletteTokens, parseCustomPalettes } from '../utils/palettes'
import { isPaletteId, themeId } from '../utils/themes'

export type ThemePreference = 'dark' | 'light' | 'system'
export type Theme = 'dark' | 'light'

const preference = ref<ThemePreference>('system')
const palette = ref<PaletteId>('kontor')
const theme = ref<Theme>('dark')
const customPalettes = ref<CustomPalette[]>([])
const CUSTOM_KEY = 'agent-custom-palettes'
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

/** The colours of a palette that has no block in tokens.css. */
function colorsOf(id: PaletteId): Palette | undefined {
  return [...DEV_PALETTES, ...customPalettes.value].find(p => p.id === id)
}

/** Inline tokens for an element that shows `id` in `mode`; nothing where `data-theme` alone does it. */
function tokensOf(id: PaletteId, mode: Theme): Record<string, string> | undefined {
  const colors = colorsOf(id)
  return colors && paletteTokens(colors[mode], mode)
}

// Of a palette in tokens.css, the colours a new palette can start from.
const TOKEN_OF: PaletteColors = { bg: '--bg', ink: '--ink', accent: '--brick', green: '--patina', yellow: '--signal-fill', red: '--danger', blue: '--info' }

function readColors(id: PaletteId, mode: Theme): PaletteColors {
  const probe = document.createElement('span')
  probe.dataset.theme = themeId(id, mode)
  document.body.appendChild(probe)
  const style = getComputedStyle(probe)
  const colors = Object.fromEntries(Object.entries(TOKEN_OF).map(([k, token]) => [k, style.getPropertyValue(token).trim()])) as PaletteColors
  probe.remove()
  return colors
}

function applyTokens() {
  const { style } = document.documentElement
  // The early script cannot compute them, so it gets both modes ready-made.
  const both = colorsOf(palette.value) && { dark: tokensOf(palette.value, 'dark')!, light: tokensOf(palette.value, 'light')! }
  for (const name of Array.from(style).filter(n => n.startsWith('--')))
    style.removeProperty(name)
  for (const [name, value] of Object.entries(both?.[theme.value] ?? {}))
    style.setProperty(name, value)
  if (typeof localStorage === 'undefined')
    return
  if (both)
    localStorage.setItem('agent-palette-tokens', JSON.stringify(both))
  else
    localStorage.removeItem('agent-palette-tokens')
}

// data-theme drives the tokens; .dark stays in sync for the `dark:` variants and canvas readers.
function applyTheme() {
  const el = document.documentElement
  applyTokens()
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
  customPalettes.value = parseCustomPalettes(typeof localStorage !== 'undefined' ? localStorage.getItem(CUSTOM_KEY) : null)
  palette.value = isPaletteId(storedPalette)
    ? storedPalette
    : customPalettes.value.find(p => p.id === storedPalette)?.id ?? 'kontor'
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

  /** Adds or replaces one of the user's palettes and switches to it. */
  function savePalette(p: CustomPalette) {
    // Another tab may have saved one since this one loaded.
    const saved = parseCustomPalettes(localStorage.getItem(CUSTOM_KEY))
    customPalettes.value = saved.some(s => s.id === p.id) ? saved.map(s => s.id === p.id ? p : s) : [...saved, p]
    localStorage.setItem(CUSTOM_KEY, JSON.stringify(customPalettes.value))
    palette.value = p.id
    applyTheme()
  }

  function deletePalette(id: PaletteId) {
    customPalettes.value = parseCustomPalettes(localStorage.getItem(CUSTOM_KEY)).filter(p => p.id !== id)
    localStorage.setItem(CUSTOM_KEY, JSON.stringify(customPalettes.value))
    if (palette.value === id)
      palette.value = 'kontor'
  }

  /** The colours a palette is made of, to start a new one from. */
  function paletteColors(id: PaletteId): Pick<Palette, 'dark' | 'light'> {
    const colors = colorsOf(id)
    return colors
      ? { dark: { ...colors.dark }, light: { ...colors.light } }
      : { dark: readColors(id, 'dark'), light: readColors(id, 'light') }
  }

  function toggleTheme() {
    preference.value = preference.value === 'dark' ? 'light' : 'dark'
  }

  return { theme, preference, palette: computed(() => palette.value), customPalettes, setTheme, setPalette, toggleTheme, tokensOf, paletteColors, savePalette, deletePalette }
}
