// SSOT for theme ids. Mirrors the `[data-theme="…"]` blocks in src/styles/tokens.css.
export const MODES = ['dark', 'light'] as const
export type Mode = typeof MODES[number]

export const PALETTES = [
  { id: 'kontor', label: 'Kontor' },
  { id: 'graphite', label: 'Graphite' },
  { id: 'forest', label: 'Forest' },
  { id: 'plum', label: 'Plum' },
] as const
export type PaletteId = typeof PALETTES[number]['id']

export type ThemeId = Mode | `${Exclude<PaletteId, 'kontor'>}-${Mode}`

/** Theme id = mode for palette Kontor, else `palette-mode`. */
export function themeId(palette: PaletteId, mode: Mode): ThemeId {
  return (palette === 'kontor' ? mode : `${palette}-${mode}`) as ThemeId
}

export const THEME_IDS: readonly ThemeId[] = PALETTES.flatMap(p => MODES.map(m => themeId(p.id, m)))

export function isPaletteId(v: unknown): v is PaletteId {
  return PALETTES.some(p => p.id === v)
}
