import { beforeEach, describe, expect, it, vi } from 'vitest'

const store: Record<string, string> = {}
globalThis.localStorage = {
  getItem: (k: string) => store[k] ?? null,
  setItem: (k: string, v: string) => { store[k] = v },
  removeItem: (k: string) => { delete store[k] },
  clear: () => { Object.keys(store).forEach(k => delete store[k]) },
  length: 0,
  key: () => null,
}

async function fresh() {
  vi.resetModules()
  const links = await import('./crossLinks')
  const { useViewState } = await import('./useViewState')
  return { ...links, activeView: useViewState().activeView }
}

describe('crossLinks', () => {
  beforeEach(() => localStorage.clear())

  it('opens an agent in Fleet', async () => {
    const { openFleetAgent, fleetFocusKey, activeView } = await fresh()
    expect(fleetFocusKey.value).toBeNull()
    openFleetAgent('local:sess-1')
    expect(fleetFocusKey.value).toBe('local:sess-1')
    expect(activeView.value).toBe('fleet')
  })

  it('opens a note in Know-how', async () => {
    const { openNote, noteFocusPath, activeView } = await fresh()
    expect(noteFocusPath.value).toBeNull()
    openNote('Projects/kontor.md')
    expect(noteFocusPath.value).toBe('Projects/kontor.md')
    expect(activeView.value).toBe('knowhow')
  })
})
