import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import script from '../../../public/theme-init.js?raw'
import { PALETTES } from '../../utils/themes'

let lightMatches = false
let mqlListener: (() => void) | null = null

beforeEach(() => {
  vi.resetModules()
  localStorage.clear()
  document.documentElement.className = ''
  document.documentElement.removeAttribute('data-theme')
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

  it('a shared theme wins until it is taken back, then the own one returns', async () => {
    localStorage.setItem('agent-theme', 'light')
    const t = await load()
    const { applySharedTheme } = await import('../useTheme')
    applySharedTheme('appearance.mode', 'dark')
    applySharedTheme('appearance.palette', 'plum')
    expect(document.documentElement.dataset.theme).toBe('plum-dark')
    expect(localStorage.getItem('agent-theme')).toBe('light')
    applySharedTheme('appearance.mode', '')
    applySharedTheme('appearance.palette', '')
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(t.preference.value).toBe('light')
  })

  it('a pick is saved for every browser only while the theme is shared', async () => {
    const fetchMock = vi.fn(async () => new Response('{}'))
    vi.stubGlobal('fetch', fetchMock)
    const t = await load()
    t.setTheme('light')
    expect(fetchMock).not.toHaveBeenCalled()
    const { applySharedTheme } = await import('../useTheme')
    applySharedTheme('appearance.mode', 'dark')
    t.setTheme('light')
    expect(t.theme.value).toBe('light')
    expect(fetchMock).toHaveBeenCalledExactlyOnceWith('/api/settings/appearance.mode', expect.objectContaining({ method: 'PATCH', body: '{"value":"light"}' }))
    vi.unstubAllGlobals()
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
})

// public/theme-init.js paints the theme before the app loads; it must pick what useTheme picks.
describe('theme-init.js parity', () => {
  const snapshot = () => [document.documentElement.dataset.theme, document.documentElement.classList.contains('dark')]
  const prefs = [null, 'dark', 'light', 'system', 'bogus']
  const palettes = [null, 'neon', ...PALETTES.map(p => p.id)]

  it('prefers the shared theme', async () => {
    localStorage.setItem('agent-theme', 'light')
    localStorage.setItem('agent-palette', 'forest')
    localStorage.setItem('shared-theme', 'dark')
    localStorage.setItem('shared-palette', 'plum')
    // eslint-disable-next-line no-new-func
    new Function(script)()
    expect(snapshot()).toEqual(['plum-dark', true])
    await load()
    expect(snapshot()).toEqual(['plum-dark', true])
  })

  for (const pref of prefs) {
    for (const pal of palettes) {
      for (const light of [false, true]) {
        it(`theme=${pref} palette=${pal} osLight=${light}`, async () => {
          if (pref)
            localStorage.setItem('agent-theme', pref)
          if (pal)
            localStorage.setItem('agent-palette', pal)
          lightMatches = light
          // eslint-disable-next-line no-new-func
          new Function(script)()
          const early = snapshot()
          document.documentElement.className = ''
          document.documentElement.removeAttribute('data-theme')
          await load()
          expect(early).toEqual(snapshot())
        })
      }
    }
  }
})
