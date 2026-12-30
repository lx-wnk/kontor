import type { PaletteId } from '../utils/themes'
import { computed, reactive, ref } from 'vue'
import { isPaletteId, themeId } from '../utils/themes'
import { toast } from './useToast'

export type ThemePreference = 'dark' | 'light' | 'system'
export type Theme = 'dark' | 'light'

// What this browser chose, and what the server's appearance.* settings say. A shared
// value wins while it is set; the own one stays stored, so undoing the shared one
// brings it back. public/theme-init.js reads the same four keys.
const own = reactive<{ mode: ThemePreference, palette: PaletteId }>({ mode: 'system', palette: 'kontor' })
const shared = reactive<{ mode: ThemePreference | '', palette: PaletteId | '' }>({ mode: '', palette: '' })
const osLight = ref(false)
let initialized = false

const preference = computed(() => shared.mode || own.mode)
const palette = computed(() => shared.palette || own.palette)
const theme = computed<Theme>(() => {
  if (preference.value === 'system')
    return osLight.value ? 'light' : 'dark'
  return preference.value
})

function isPreference(v: unknown): v is ThemePreference {
  return v === 'light' || v === 'dark' || v === 'system'
}

function stored(key: string): string | null {
  return typeof localStorage !== 'undefined' ? localStorage.getItem(key) : null
}

function store(key: string, value: string) {
  if (typeof localStorage === 'undefined')
    return
  if (value)
    localStorage.setItem(key, value)
  else
    localStorage.removeItem(key)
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

  const mode = stored('agent-theme')
  own.mode = isPreference(mode) ? mode : 'system'
  const ownPalette = stored('agent-palette')
  own.palette = isPaletteId(ownPalette) ? ownPalette : 'kontor'
  const sharedMode = stored('shared-theme')
  shared.mode = isPreference(sharedMode) ? sharedMode : ''
  const sharedPalette = stored('shared-palette')
  shared.palette = isPaletteId(sharedPalette) ? sharedPalette : ''

  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    const query = window.matchMedia('(prefers-color-scheme: light)')
    osLight.value = query.matches
    query.addEventListener('change', () => {
      osLight.value = window.matchMedia('(prefers-color-scheme: light)').matches
      applyTheme()
    })
  }
  applyTheme()
}

/** Takes over a server setting (`appearance.mode`, `appearance.palette`); empty means this browser's own choice. */
export function applySharedTheme(key: string, value: string) {
  initTheme()
  if (key === 'appearance.mode') {
    shared.mode = isPreference(value) ? value : ''
    store('shared-theme', shared.mode)
  }
  else if (key === 'appearance.palette') {
    shared.palette = isPaletteId(value) ? value : ''
    store('shared-palette', shared.palette)
  }
  applyTheme()
}

async function saveShared(key: string, value: string) {
  try {
    const res = await fetch(`/api/settings/${key}`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ value }),
    })
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
  }
  catch {
    toast.error('The theme was not saved. It lasts until you reload.')
  }
}

export function useTheme() {
  initTheme()

  function setTheme(pref: ThemePreference) {
    own.mode = pref
    store('agent-theme', pref)
    if (shared.mode) {
      applySharedTheme('appearance.mode', pref)
      void saveShared('appearance.mode', pref)
    }
    applyTheme()
  }

  function setPalette(p: PaletteId) {
    own.palette = p
    store('agent-palette', p)
    if (shared.palette) {
      applySharedTheme('appearance.palette', p)
      void saveShared('appearance.palette', p)
    }
    applyTheme()
  }

  function toggleTheme() {
    setTheme(preference.value === 'dark' ? 'light' : 'dark')
  }

  return { theme, preference, palette, setTheme, setPalette, toggleTheme }
}
