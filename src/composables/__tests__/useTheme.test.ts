import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import script from '../../../public/theme-init.js?raw'
import { DEV_PALETTES } from '../../utils/palettes'
import { PALETTES } from '../../utils/themes'

let lightMatches = false
let mqlListener: (() => void) | null = null

beforeEach(() => {
  vi.resetModules()
  localStorage.clear()
  document.documentElement.className = ''
  document.documentElement.removeAttribute('data-theme')
  document.documentElement.removeAttribute('style')
  lightMatches = false
  mqlListener = null
  window.matchMedia = vi.fn(() => ({
    get matches() { return lightMatches },
    addEventListener: (_: string, cb: () => void) => { mqlListener = cb },
  })) as unknown as typeof window.matchMedia
})

async function load() {
  const { useTheme } = await import('../useTheme')
  return useTheme()
}

describe('useTheme', () => {
  it('applies data-theme and syncs .dark', async () => {
    localStorage.setItem('agent-theme', 'dark')
    localStorage.setItem('agent-palette', 'plum')
    await load()
    const el = document.documentElement
    expect(el.dataset.theme).toBe('plum-dark')
    expect(el.classList.contains('dark')).toBe(true)
  })

  it('persists palette and drops .dark in light mode', async () => {
    const t = await load()
    t.setTheme('light')
    t.setPalette('forest')
    await nextTick()
    const el = document.documentElement
    expect(el.dataset.theme).toBe('forest-light')
    expect(el.classList.contains('dark')).toBe(false)
    expect(localStorage.getItem('agent-palette')).toBe('forest')
    expect(localStorage.getItem('agent-theme')).toBe('light')
  })

  it('ignores an unknown stored palette', async () => {
    localStorage.setItem('agent-palette', 'neon')
    localStorage.setItem('agent-theme', 'light')
    const t = await load()
    expect(t.palette.value).toBe('kontor')
    expect(document.documentElement.dataset.theme).toBe('light')
  })

  it('follows prefers-color-scheme in system mode', async () => {
    const t = await load()
    expect(t.theme.value).toBe('dark')
    lightMatches = true
    mqlListener!()
    expect(t.theme.value).toBe('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('toggleTheme flips the mode', async () => {
    localStorage.setItem('agent-theme', 'dark')
    const t = await load()
    t.toggleTheme()
    await nextTick()
    expect(t.theme.value).toBe('light')
  })

  it('toggleTheme keeps the chosen palette', async () => {
    localStorage.setItem('agent-theme', 'dark')
    localStorage.setItem('agent-palette', 'plum')
    const t = await load()
    t.toggleTheme()
    await nextTick()
    expect(document.documentElement.dataset.theme).toBe('plum-light')
    expect(t.palette.value).toBe('plum')
  })

  it('sets the tokens of a palette that is not in tokens.css, and takes them away again', async () => {
    const t = await load()
    t.setTheme('dark')
    t.setPalette('dracula')
    await nextTick()
    const { style, dataset } = document.documentElement
    expect(dataset.theme).toBe('dracula-dark')
    expect(style.getPropertyValue('--bg')).toBe('#282A36')
    t.setTheme('light')
    await nextTick()
    expect(style.getPropertyValue('--bg')).toBe('#FFFBEB')
    t.setPalette('plum')
    await nextTick()
    expect(style.getPropertyValue('--bg')).toBe('')
    expect(localStorage.getItem('agent-palette-tokens')).toBeNull()
  })

  it('keeps a palette per mode, and a theme without a light mode out of light', async () => {
    let t = await load()
    t.setTheme('light')
    t.setPalette('gruvbox')
    t.setPalette('synthwave-84')
    await nextTick()
    expect({ ...t.palettes }).toEqual({ dark: 'synthwave-84', light: 'gruvbox' })
    expect(document.documentElement.dataset.theme).toBe('gruvbox-light')
    t.setPalette('plum', 'light')
    t.toggleTheme()
    await nextTick()
    expect(document.documentElement.dataset.theme).toBe('synthwave-84-dark')

    vi.resetModules()
    t = await load()
    expect({ ...t.palettes }).toEqual({ dark: 'synthwave-84', light: 'plum' })
    t.setPalette('nord')
    await nextTick()
    expect({ ...t.palettes }).toEqual({ dark: 'nord', light: 'nord' })
    expect(localStorage.getItem('agent-palette-light')).toBeNull()
  })

  it('saves, changes, reloads and deletes a palette of the user', async () => {
    localStorage.setItem('agent-theme', 'dark')
    let t = await load()
    const mine = { id: 'custom-a1' as const, label: 'Mine', ...t.paletteColors('nord') }
    t.savePalette(mine)
    t.setPalette('custom-a1')
    t.savePalette({ ...mine, dark: { ...mine.dark, bg: '#101010' } })
    await nextTick()
    expect(t.customPalettes.value).toHaveLength(1)
    expect(document.documentElement.dataset.theme).toBe('custom-a1-dark')
    expect(document.documentElement.style.getPropertyValue('--bg')).toBe('#101010')

    vi.resetModules()
    t = await load()
    expect(t.palette.value).toBe('custom-a1')
    t.deletePalette('custom-a1')
    await nextTick()
    expect(t.palette.value).toBe('kontor')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('agent-custom-palettes')).toBe('[]')
  })
})

// public/theme-init.js paints the theme before the app loads; it must pick what useTheme picks.
describe('theme-init.js parity', () => {
  const snapshot = () => [document.documentElement.dataset.theme, document.documentElement.classList.contains('dark'), document.documentElement.style.cssText]
  const prefs = [null, 'dark', 'light', 'system', 'bogus']
  const palettes = [null, 'neon', 'custom-a1', ...PALETTES.map(p => p.id)]

  const cases = [...palettes.map(pal => [pal, null]), ['plum', 'dracula'], ['dracula', 'plum'], ['dracula', 'kontor'], ['synthwave-84', 'custom-a1'], ['nord', 'neon'], ['nord', 'synthwave-84']]

  for (const pref of prefs) {
    for (const [pal, palLight] of cases) {
      for (const light of [false, true]) {
        it(`theme=${pref} palette=${pal} light palette=${palLight} osLight=${light}`, async () => {
          if (palLight)
            localStorage.setItem('agent-palette-light', palLight)
          if (pref)
            localStorage.setItem('agent-theme', pref)
          if (pal)
            localStorage.setItem('agent-palette', pal)
          localStorage.setItem('agent-custom-palettes', JSON.stringify([{ ...DEV_PALETTES[0], id: 'custom-a1' }]))
          lightMatches = light
          await load() // the visit that chose the palette
          vi.resetModules()
          document.documentElement.removeAttribute('style')
          // eslint-disable-next-line no-new-func
          new Function(script)()
          const early = snapshot()
          document.documentElement.className = ''
          document.documentElement.removeAttribute('data-theme')
          document.documentElement.removeAttribute('style')
          await load()
          expect(early).toEqual(snapshot())
        })
      }
    }
  }
})
