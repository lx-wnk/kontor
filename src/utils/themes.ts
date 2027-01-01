import type { CustomPaletteId } from './palettes'
import { DEV_PALETTES } from './palettes'

// SSOT for theme ids. The first four palettes have `[data-theme="…"]` blocks in
// src/styles/tokens.css, the others get their tokens from palettes.ts.
export const MODES = ['dark', 'light'] as const
export type Mode = typeof MODES[number]

export const PALETTES = [
  { id: 'kontor', label: 'Kontor' },
  { id: 'graphite', label: 'Graphite' },
  { id: 'forest', label: 'Forest' },
  { id: 'plum', label: 'Plum' },
  ...DEV_PALETTES,
] as const
export type PaletteId = typeof PALETTES[number]['id'] | CustomPaletteId

export type ThemeId = Mode | `${Exclude<PaletteId, 'kontor'>}-${Mode}`

/** Theme id = mode for palette Kontor, else `palette-mode`. */
export function themeId(palette: PaletteId, mode: Mode): ThemeId {
  return (palette === 'kontor' ? mode : `${palette}-${mode}`) as ThemeId
}

export const THEME_IDS: readonly ThemeId[] = PALETTES.flatMap(p => MODES.map(m => themeId(p.id, m)))

/** Whether `v` is a palette Kontor ships; the user's own ones are in useTheme. */
export function isPaletteId(v: unknown): v is typeof PALETTES[number]['id'] {
  return PALETTES.some(p => p.id === v)
}
