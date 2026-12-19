import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'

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
