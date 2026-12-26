import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const subscribeSse = vi.hoisted(() => vi.fn())
vi.mock('../sseConnection', () => ({ subscribeSse }))
const toastError = vi.hoisted(() => vi.fn())
vi.mock('../useToast', () => ({ toast: { error: toastError } }))

const fetchMock = vi.fn()
const json = (status: number, body: unknown) => ({ ok: status < 400, status, json: async () => body })

// The module keeps its state for the life of the page, so every test loads its own.
async function load() {
  vi.resetModules()
  return import('../usePairing')
}

describe('usePairing', () => {
  beforeEach(() => {
    localStorage.clear()
    history.replaceState(null, '', '/?view=fleet')
    fetchMock.mockReset()
    subscribeSse.mockReset()
    toastError.mockReset()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => vi.unstubAllGlobals())

  it('swaps the code in the address for a pairing and removes it first', async () => {
    history.replaceState(null, '', '/?view=fleet#pair=n.1.2.mac')
    fetchMock.mockImplementation(async () => {
      expect(location.href).toMatch(/\/\?view=fleet$/)
      return json(200, { token: 'tok' })
    })
    const { startPairing, usePairing, postDecision } = await load()
    await startPairing()
    expect(fetchMock.mock.calls[0]![0]).toBe('/api/pairing')
    expect(JSON.parse(fetchMock.mock.calls[0]![1].body)).toEqual({ code: 'n.1.2.mac' })
    expect(usePairing().paired.value).toBe(true)

    await postDecision('/api/x', { id: 1 })
    expect(fetchMock.mock.calls[1]![1].headers).toMatchObject({ 'X-Kontor-Pairing': 'tok' })
  })

  it('says why a used code did not pair', async () => {
    history.replaceState(null, '', '/#pair=old')
    fetchMock.mockResolvedValue(json(401, { error: 'this link has expired or was already used' }))
    const { startPairing } = await load()
    await startPairing()
    expect(toastError).toHaveBeenCalledWith(expect.stringContaining('expired or was already used'))
    expect(localStorage.length).toBe(0)
  })

  it('asks on every connect, and again when a decision is refused', async () => {
    fetchMock.mockResolvedValue(json(200, { paired: true }))
    const { startPairing, usePairing, postDecision } = await load()
    await startPairing()
    expect(fetchMock).not.toHaveBeenCalled()
    subscribeSse.mock.calls[0]![0].onUp()
    await vi.waitFor(() => expect(usePairing().paired.value).toBe(true))

    fetchMock.mockImplementation(async (url: string) => url === '/api/pairing' ? json(200, { paired: false }) : json(401, {}))
    await postDecision('/api/x', {})
    await vi.waitFor(() => expect(usePairing().paired.value).toBe(false))
  })
})
