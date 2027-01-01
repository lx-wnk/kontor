import type { CustomPalette, Palette, PaletteColors } from '../utils/palettes'
import type { PaletteId } from '../utils/themes'
import { computed, reactive, readonly, ref, watch } from 'vue'
import { DEV_PALETTES, paletteTokens, parseCustomPalettes } from '../utils/palettes'
import { isPaletteId, MODES, themeId } from '../utils/themes'

export type ThemePreference = 'dark' | 'light' | 'system'
export type Theme = 'dark' | 'light'

const preference = ref<ThemePreference>('system')
// The palette of each mode. Stored as `agent-palette`, plus `agent-palette-light` where light has its own.
const palettes = reactive<Record<Theme, PaletteId>>({ dark: 'kontor', light: 'kontor' })
const theme = ref<Theme>('dark')
const palette = computed(() => palettes[theme.value])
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

/** False for a theme that has only a dark mode, asked about light. */
function hasMode(id: PaletteId, mode: Theme): boolean {
  const colors = colorsOf(id)
  return !colors || !!colors[mode]
}

/** Inline tokens for an element that shows `id` in `mode`; nothing where `data-theme` alone does it. */
function tokensOf(id: PaletteId, mode: Theme): Record<string, string> | undefined {
  const colors = colorsOf(id)?.[mode]
  return colors && paletteTokens(colors, mode)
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
  const both = { dark: tokensOf(palettes.dark, 'dark'), light: tokensOf(palettes.light, 'light') }
  for (const name of Array.from(style).filter(n => n.startsWith('--')))
    style.removeProperty(name)
  for (const [name, value] of Object.entries(both[theme.value] ?? {}))
    style.setProperty(name, value)
  if (typeof localStorage === 'undefined')
    return
  if (both.dark || both.light)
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

function known(id: string | null, mode: Theme): PaletteId {
  const found = isPaletteId(id) ? id : customPalettes.value.find(p => p.id === id)?.id
  return found && hasMode(found, mode) ? found : 'kontor'
}

function initTheme() {
  if (initialized)
    return
  initialized = true

  const stored = (typeof localStorage !== 'undefined' ? localStorage.getItem('agent-theme') : null) as ThemePreference | null
  preference.value = stored === 'light' || stored === 'dark' || stored === 'system'
    ? stored
    : 'system'
  if (typeof localStorage !== 'undefined') {
    customPalettes.value = parseCustomPalettes(localStorage.getItem(CUSTOM_KEY))
    const both = localStorage.getItem('agent-palette')
    palettes.dark = known(both, 'dark')
    palettes.light = known(localStorage.getItem('agent-palette-light') ?? both, 'light')
  }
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

  watch(palettes, ({ dark, light }) => {
    applyTheme()
    if (typeof localStorage === 'undefined')
      return
    localStorage.setItem('agent-palette', dark)
    if (light === dark)
      localStorage.removeItem('agent-palette-light')
    else
      localStorage.setItem('agent-palette-light', light)
  })
}

export function useTheme() {
  initTheme()

  function setTheme(pref: ThemePreference) {
    preference.value = pref
  }

  /** Chooses a palette for one mode, or for every mode it has. */
  function setPalette(p: PaletteId, mode?: Theme) {
    for (const m of mode ? [mode] : MODES) {
      if (hasMode(p, m))
        palettes[m] = p
    }
  }

  /** Adds or replaces one of the user's palettes. */
  function savePalette(p: CustomPalette) {
    // Another tab may have saved one since this one loaded.
    const saved = parseCustomPalettes(localStorage.getItem(CUSTOM_KEY))
    customPalettes.value = saved.some(s => s.id === p.id) ? saved.map(s => s.id === p.id ? p : s) : [...saved, p]
    localStorage.setItem(CUSTOM_KEY, JSON.stringify(customPalettes.value))
    applyTheme()
  }

  function deletePalette(id: PaletteId) {
    customPalettes.value = parseCustomPalettes(localStorage.getItem(CUSTOM_KEY)).filter(p => p.id !== id)
    localStorage.setItem(CUSTOM_KEY, JSON.stringify(customPalettes.value))
    for (const m of MODES) {
      if (palettes[m] === id)
        palettes[m] = 'kontor'
    }
  }

  /** The colours a palette is made of, to start a new one from. A mode it does not have starts from Kontor's. */
  function paletteColors(id: PaletteId): Pick<CustomPalette, Theme> {
    const colors = (mode: Theme) => ({ ...(colorsOf(id)?.[mode] ?? readColors(hasMode(id, mode) ? id : 'kontor', mode)) })
    return { dark: colors('dark'), light: colors('light') }
  }

  function toggleTheme() {
    preference.value = preference.value === 'dark' ? 'light' : 'dark'
  }

  return { theme, preference, palette, palettes: readonly(palettes), customPalettes, setTheme, setPalette, toggleTheme, hasMode, tokensOf, paletteColors, savePalette, deletePalette }
}
