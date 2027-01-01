// Palettes made of a few colours per mode: the ones Kontor ships next to those in
// tokens.css, and the ones a user makes. paletteTokens turns them into the tokens.
export const COLOR_KEYS = ['bg', 'ink', 'accent', 'green', 'yellow', 'red', 'blue'] as const
export type PaletteColors = Record<typeof COLOR_KEYS[number], string>
/** `light` is missing where a theme has only a dark mode. */
export interface Palette { id: string, label: string, dark: PaletteColors, light?: PaletteColors }

function c(...hex: [string, string, string, string, string, string, string]): PaletteColors {
  return Object.fromEntries(COLOR_KEYS.map((k, i) => [k, hex[i]])) as PaletteColors
}

// The themes' own colours. `yellow` only ever means "needs you", so the accent is never a theme's yellow.
export const DEV_PALETTES = [
  { id: 'github', label: 'GitHub', dark: c('#0D1117', '#F0F6FC', '#58A6FF', '#3FB950', '#D29922', '#FF7B72', '#39C5CF'), light: c('#FFFFFF', '#1F2328', '#0969DA', '#116329', '#9A6700', '#CF222E', '#1B7C83') },
  { id: 'one', label: 'One Dark / Light', dark: c('#282C34', '#ABB2BF', '#61AFEF', '#98C379', '#E5C07B', '#E06C75', '#56B6C2'), light: c('#FAFAFA', '#383A42', '#4078F2', '#50A14F', '#C18401', '#E45649', '#0184BC') },
  { id: 'dracula', label: 'Dracula / Alucard', dark: c('#282A36', '#F8F8F2', '#BD93F9', '#50FA7B', '#F1FA8C', '#FF5555', '#8BE9FD'), light: c('#FFFBEB', '#1F1F1F', '#644AC9', '#14710A', '#846E15', '#CB3A2A', '#036A96') },
  { id: 'ayu', label: 'Ayu', dark: c('#10141C', '#BFBDB6', '#FF8F40', '#AAD94C', '#E6B450', '#F07178', '#59C2FF'), light: c('#FCFCFC', '#5C6166', '#FA8532', '#86B300', '#EBA400', '#E65050', '#22A4E6') },
  { id: 'monokai', label: 'Monokai', dark: c('#2D2A2E', '#FCFCFA', '#FC9867', '#A9DC76', '#FFD866', '#FF6188', '#78DCE8'), light: c('#FAF4F2', '#29242A', '#E16032', '#269D69', '#CC7A0A', '#E14775', '#1C8CA8') },
  { id: 'night-owl', label: 'Night Owl', dark: c('#011627', '#D6DEEB', '#C792EA', '#22DA6E', '#FFCB8B', '#EF5350', '#82AAFF'), light: c('#FBFBFB', '#403F53', '#994CC3', '#08916A', '#E0AF02', '#DE3D3B', '#288ED7') },
  { id: 'tokyo-night', label: 'Tokyo Night', dark: c('#1A1B26', '#A9B1D6', '#7AA2F7', '#9ECE6A', '#E0AF68', '#F7768E', '#7DCFFF'), light: c('#E1E2E7', '#3760BF', '#2E7DE9', '#587539', '#8C6C3E', '#F52A65', '#007197') },
  { id: 'catppuccin', label: 'Catppuccin', dark: c('#1E1E2E', '#CDD6F4', '#CBA6F7', '#A6E3A1', '#F9E2AF', '#F38BA8', '#89B4FA'), light: c('#EFF1F5', '#4C4F69', '#8839EF', '#40A02B', '#DF8E1D', '#D20F39', '#1E66F5') },
  // Nord publishes no light theme; this one uses its Snow Storm, Polar Night, Frost and Aurora colours.
  { id: 'nord', label: 'Nord', dark: c('#2E3440', '#D8DEE9', '#88C0D0', '#A3BE8C', '#EBCB8B', '#BF616A', '#81A1C1'), light: c('#ECEFF4', '#2E3440', '#5E81AC', '#A3BE8C', '#EBCB8B', '#BF616A', '#88C0D0') },
  { id: 'gruvbox', label: 'Gruvbox', dark: c('#282828', '#EBDBB2', '#FE8019', '#B8BB26', '#FABD2F', '#FB4934', '#83A598'), light: c('#FBF1C7', '#3C3836', '#AF3A03', '#79740E', '#B57614', '#9D0006', '#076678') },
  { id: 'material', label: 'Material', dark: c('#263238', '#EEFFFF', '#80CBC4', '#C3E88D', '#FFCB6B', '#F07178', '#82AAFF'), light: c('#FAFAFA', '#90A4AE', '#39ADB5', '#91B859', '#E2931D', '#E53935', '#6182B8') },
  { id: 'synthwave-84', label: 'SynthWave \'84', dark: c('#262335', '#FFFFFF', '#FF7EDB', '#72F1B8', '#FEDE5D', '#FE4450', '#36F9F6') },
] as const satisfies readonly Palette[]

const HEX = /^#[0-9a-f]{6}$/i
const CUSTOM_ID = /^custom-[a-z0-9]+$/

type Rgb = [number, number, number]
type Mode = 'dark' | 'light'

export const isHex = (v: unknown): v is string => typeof v === 'string' && HEX.test(v)

const rgb = (hex: string) => [1, 3, 5].map(i => Number.parseInt(hex.slice(i, i + 2), 16)) as Rgb
const toHex = (v: Rgb) => `#${v.map(n => Math.round(n).toString(16).padStart(2, '0')).join('').toUpperCase()}`
const mix = (a: string, b: string, share: number) => toHex(rgb(a).map((v, i) => v + (rgb(b)[i] - v) * share) as Rgb)
const alpha = (hex: string, a: number) => `rgba(${rgb(hex).join(', ')}, ${a})`

function luminance(hex: string): number {
  const [r, g, b] = rgb(hex).map((n) => {
    const v = n / 255
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

export function contrast(a: string, b: string): number {
  const [dark, light] = [luminance(a), luminance(b)].sort((x, y) => x - y)
  return (light + 0.05) / (dark + 0.05)
}

const WHITE = '#FFFFFF'
const BLACK = '#000000'

// The background and the surfaces on it; the last one is the hardest to read on.
function surfaces({ bg, ink }: PaletteColors, mode: Mode): [string, string, string, string] {
  return mode === 'dark'
    ? [bg, mix(bg, ink, 0.03), mix(bg, ink, 0.06), mix(bg, ink, 0.1)]
    : [bg, mix(bg, WHITE, 0.6), mix(bg, ink, 0.05), mix(bg, ink, 0.09)]
}

/** Whether text can be readable on this background: dark enough for the dark mode, light enough for the light one. */
export function backgroundFits(colors: PaletteColors, mode: Mode): boolean {
  return contrast(surfaces(colors, mode)[3], mode === 'dark' ? WHITE : BLACK) >= 7.5
}

/** Every token of a `[data-theme]` block. A text colour too close to the surfaces moves towards white or black until it is readable. */
export function paletteTokens(colors: PaletteColors, mode: Mode): Record<string, string> {
  const dark = mode === 'dark'
  const [bg, surface1, surface2, surface3] = surfaces(colors, mode)
  const soft = dark ? 0.12 : 0.08
  const readable = (hex: string, min = 4.55, tinted = false) => {
    let out = hex
    for (let share = 0.02; share <= 1.001; share += 0.02) {
      // A badge writes a colour on its own tint.
      if (contrast(out, surface3) >= min && (!tinted || contrast(out, mix(surface2, out, soft)) >= min))
        break
      out = mix(hex, dark ? WHITE : BLACK, share)
    }
    return out
  }
  const ink = readable(colors.ink, 7)
  const onFill = dark ? bg : WHITE
  const [brick, patina, signal, danger, info] = [colors.accent, colors.green, colors.yellow, colors.red, colors.blue].map(h => readable(h, 4.55, true))
  return {
    '--bg': bg,
    '--surface-1': surface1,
    '--surface-2': surface2,
    '--surface-3': surface3,
    '--line': alpha(ink, dark ? 0.16 : 0.12),
    '--line-strong': alpha(ink, dark ? 0.3 : 0.24),
    '--ink': ink,
    '--ink-soft': readable(mix(ink, bg, 0.18), 5.5),
    '--ink-mute': readable(mix(ink, bg, 0.36)),
    '--on-ink': onFill,
    '--brick': brick,
    '--brick-soft': alpha(brick, soft),
    '--on-brick': onFill,
    '--patina': patina,
    '--patina-soft': alpha(patina, soft),
    '--signal': signal,
    '--signal-fill': colors.yellow,
    '--signal-soft': alpha(colors.yellow, soft),
    '--on-signal': contrast(colors.yellow, BLACK) >= contrast(colors.yellow, WHITE) ? BLACK : WHITE,
    '--danger': danger,
    '--danger-soft': alpha(danger, soft),
    '--on-danger': onFill,
    '--info': info,
    '--info-soft': alpha(info, soft),
    '--focus': info,
    '--shadow-overlay': `0 16px 48px ${dark ? 'rgba(0, 0, 0, 0.48)' : alpha(ink, 0.16)}`,
  }
}

const isColors = (v: unknown): v is PaletteColors => !!v && typeof v === 'object' && COLOR_KEYS.every(k => isHex((v as PaletteColors)[k]))

/** The user's own palettes as stored in the browser; anything unreadable is left out. */
export function parseCustomPalettes(json: string | null): CustomPalette[] {
  try {
    const list: unknown = JSON.parse(json ?? '[]')
    return Array.isArray(list)
      ? list.filter(p => typeof p?.id === 'string' && CUSTOM_ID.test(p.id) && typeof p.label === 'string' && isColors(p.dark) && isColors(p.light))
      : []
  }
  catch {
    return []
  }
}

export type CustomPaletteId = `custom-${string}`
export type CustomPalette = Required<Palette> & { id: CustomPaletteId }
