import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { MODES, PALETTES, THEME_IDS, themeId } from '../themes'

describe('themes', () => {
  it('maps palette kontor to the bare mode', () => {
    expect(themeId('kontor', 'dark')).toBe('dark')
    expect(themeId('kontor', 'light')).toBe('light')
  })

  it('maps every palette x mode combination to a unique id in THEME_IDS', () => {
    const ids = PALETTES.flatMap(p => MODES.map(m => themeId(p.id, m)))
    expect(ids).toHaveLength(8)
    expect(new Set(ids).size).toBe(8)
    expect(ids.sort()).toEqual([...THEME_IDS].sort())
    expect(themeId('plum', 'light')).toBe('plum-light')
    expect(themeId('graphite', 'dark')).toBe('graphite-dark')
  })
})

describe('tokens.css', () => {
  it('has a [data-theme] block for every theme id', () => {
    const css = readFileSync(resolve(__dirname, '../../styles/tokens.css'), 'utf8')
    for (const id of THEME_IDS)
      expect(css, id).toContain(`[data-theme="${id}"]`)
  })

  // Text in these tones is drawn at 12px and below, so it needs the full 4.5:1.
  it('keeps muted and status text readable on every surface of every theme', () => {
    const css = readFileSync(resolve(__dirname, '../../styles/tokens.css'), 'utf8')
    for (const id of THEME_IDS) {
      const block = css.split(`[data-theme="${id}"] {`)[1].split('}')[0]
      const luminance = (name: string) => {
        const hex = new RegExp(`--${name}: #([0-9A-F]{6});`, 'i').exec(block)![1]
        const [r, g, b] = [0, 2, 4].map((i) => {
          const v = Number.parseInt(hex.slice(i, i + 2), 16) / 255
          return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
        })
        return 0.2126 * r + 0.7152 * g + 0.0722 * b
      }
      for (const text of ['ink-soft', 'ink-mute', 'brick', 'patina', 'signal', 'danger', 'info']) {
        for (const surface of ['bg', 'surface-1', 'surface-2', 'surface-3']) {
          const [dark, light] = [luminance(text), luminance(surface)].sort((a, b) => a - b)
          expect((light + 0.05) / (dark + 0.05), `${id}: ${text} on ${surface}`).toBeGreaterThanOrEqual(4.5)
        }
      }
    }
  })
})
