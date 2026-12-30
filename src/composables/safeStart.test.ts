import { beforeEach, describe, expect, it, vi } from 'vitest'

const KEY = 'kontor-own-code-start'

async function load(search = '') {
  vi.resetModules()
  history.replaceState(null, '', `/${search}`)
  return import('./safeStart')
}

beforeEach(() => {
  localStorage.clear()
  vi.useFakeTimers()
  return () => {
    vi.useRealTimers()
    history.replaceState(null, '', '/')
  }
})

describe('safeStart', () => {
  it('runs own code normally, also after a start that went well', async () => {
    const { safeStart, ownCodeStarts, WATCH_MS } = await load()
    expect(safeStart.value).toBeNull()
    ownCodeStarts()
    vi.advanceTimersByTime(WATCH_MS)
    expect(localStorage.getItem(KEY)).toBeNull()
  })

  it('leaves own code out after a start that never got responsive, until told otherwise', async () => {
    const first = await load()
    first.ownCodeStarts()
    vi.setSystemTime(Date.now() + first.WATCH_MS + 1) // the page hangs: no timer runs
    expect((await load()).safeStart.value).toBe('stuck')
    expect((await load()).safeStart.value).toBe('stuck')
  })

  it('ignores a start of another tab that is still going on', async () => {
    (await load()).ownCodeStarts()
    expect((await load()).safeStart.value).toBeNull()
  })

  it('forgets the start when the page is left', async () => {
    (await load()).ownCodeStarts()
    window.dispatchEvent(new Event('pagehide'))
    expect(localStorage.getItem(KEY)).toBeNull()
  })

  it('can be asked for in the address', async () => {
    expect((await load('?safe')).safeStart.value).toBe('asked')
  })
})
