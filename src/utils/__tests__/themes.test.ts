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
