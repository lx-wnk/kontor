import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { loadPairing, savePairing } from '../pairingStore'

const subscribeSse = vi.hoisted(() => vi.fn())
vi.mock('../sseConnection', () => ({ subscribeSse }))
const toastError = vi.hoisted(() => vi.fn())
vi.mock('../useToast', () => ({ toast: { error: toastError } }))
// jsdom has no IndexedDB; the live check covers the real one.
vi.mock('../pairingStore', () => ({ loadPairing: vi.fn(), savePairing: vi.fn() }))

const KEY = 'k'.repeat(64)
const fetchMock = vi.fn()
const listen = vi.fn()
const json = (status: number, body: unknown) => ({ ok: status < 400, status, json: async () => body })

/** A Kontor that pairs one browser; `nonce` is new after each restart. */
let nonce: string
function kontor(url: string, init: RequestInit = {}) {
  if (url === '/api/pairing' && init.method === 'POST')
    return json(200, { pairing: 'id.9.13120', key: KEY })
  if (url === '/api/pairing')
    return json(200, { paired: Boolean((init.headers as Record<string, string>)?.['X-Kontor-Pairing']), nonce })
  return json(200, {})
}

/** The proof as server/internal/pairing/pairing.go computes it. */
async function proof(over: string) {
  const { createHmac } = await import('node:crypto')
  return `id.9.13120.${createHmac('sha256', KEY).update(`proof|${over}`).digest('hex')}`
}

const headerOf = (call: number) => fetchMock.mock.calls[call]![1]?.headers?.['X-Kontor-Pairing']

// The module keeps its state for the life of the page, so every test loads its own.
async function load() {
  vi.resetModules()
  return import('../usePairing')
}

describe('usePairing', () => {
  let stored: Awaited<ReturnType<typeof loadPairing>>
  beforeEach(() => {
    localStorage.clear()
    history.replaceState(null, '', '/?view=fleet')
    nonce = 'run-1'
    stored = null
    vi.mocked(loadPairing).mockImplementation(async () => stored)
    vi.mocked(savePairing).mockImplementation(async (p) => {
      stored = p
    })
    fetchMock.mockReset().mockImplementation(async (url, init) => kontor(url, init))
    subscribeSse.mockReset()
    toastError.mockReset()
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('isSecureContext', true)
    // The modules of earlier tests would answer the real ones.
    vi.stubGlobal('addEventListener', listen.mockReset())
    vi.stubGlobal('BroadcastChannel', class { postMessage() {} })
  })
  afterEach(() => vi.unstubAllGlobals())

  it('swaps the code in the address for a key it cannot give away', async () => {
    history.replaceState(null, '', '/?view=fleet#pair=n.1.2.mac')
    fetchMock.mockImplementation(async (url, init) => {
      expect(location.href).toMatch(/\/\?view=fleet$/)
      return kontor(url, init)
    })
    const { startPairing, usePairing } = await load()
    await startPairing()
    expect(JSON.parse(fetchMock.mock.calls[0]![1].body)).toEqual({ code: 'n.1.2.mac' })
    expect(usePairing().paired.value).toBe(true)
    expect(stored!.key.extractable).toBe(false)
    await expect(crypto.subtle.exportKey('raw', stored!.key)).rejects.toThrow()
    expect(localStorage.length).toBe(0)
  })

  it('pairs with a link opened in a tab that already shows Kontor', async () => {
    const { startPairing, usePairing } = await load()
    await startPairing()
    expect(fetchMock).not.toHaveBeenCalled()
    history.replaceState(null, '', '/?view=fleet#pair=n.1.2.mac')
    listen.mock.calls.find(([event]) => event === 'hashchange')![1]()
    await vi.waitFor(() => expect(usePairing().paired.value).toBe(true))
    expect(location.hash).toBe('')
  })

  it('sends a proof for this run of Kontor and this decision, never the key', async () => {
    history.replaceState(null, '', '/#pair=n.1.2.mac')
    const { startPairing, postDecision, sendDecision } = await load()
    await startPairing()
    fetchMock.mockClear()

    await sendDecision('PATCH', '/api/x', { a: 1 })
    expect(headerOf(1)).toBe(await proof('run-1\nPATCH /api/x\n{"a":1}'))
    fetchMock.mockClear()

    await postDecision('/api/x', { id: 'a', decision: 'allow' })
    expect(headerOf(1)).toBe(await proof('run-1\nPOST /api/x\n{"id":"a","decision":"allow"}'))
    nonce = 'run-2'
    await postDecision('/api/x', { id: 'a', decision: 'allow' })
    expect(headerOf(3)).toBe(await proof('run-2\nPOST /api/x\n{"id":"a","decision":"allow"}'))
    subscribeSse.mock.calls[0]![0].onUp()
    await vi.waitFor(() => expect(headerOf(5)).toBeDefined())
    expect(headerOf(5)).toBe(await proof('run-2\nGET /api/pairing\n'))
    expect(JSON.stringify(fetchMock.mock.calls)).not.toContain(KEY)
  })

  it('stays paired for this page when the browser stores nothing', async () => {
    history.replaceState(null, '', '/#pair=n.1.2.mac')
    vi.mocked(savePairing).mockRejectedValue(new Error('denied'))
    vi.mocked(loadPairing).mockRejectedValue(new Error('denied'))
    const { startPairing, postDecision } = await load()
    await startPairing()
    fetchMock.mockClear()
    await postDecision('/api/x', {})
    expect(headerOf(1)).toBeDefined()
    expect(toastError).not.toHaveBeenCalled()
  })

  it('does not spend a code where the browser has no WebCrypto', async () => {
    vi.stubGlobal('isSecureContext', false)
    vi.stubGlobal('location', { origin: 'http://kontor.lan:13120', hash: '#pair=n.1.2.mac', pathname: '/', search: '' })
    const { startPairing, usePairing } = await load()
    await startPairing()
    expect(fetchMock).not.toHaveBeenCalled()
    expect(toastError).toHaveBeenCalledWith(expect.stringContaining('https'))
    expect(usePairing().obstacle).toBe('insecure')
  })

  it('says why a used code did not pair', async () => {
    history.replaceState(null, '', '/#pair=old')
    fetchMock.mockResolvedValue(json(401, { error: 'this link has expired or was already used' }))
    const { startPairing } = await load()
    await startPairing()
    expect(toastError).toHaveBeenCalledWith(expect.stringContaining('expired or was already used'))
    expect(stored).toBeNull()
  })

  it('leads from localhost to 127.0.0.1', async () => {
    const { usePairing } = await load()
    expect(location.hostname).toBe('localhost')
    const { obstacle, address, pairCommand } = usePairing()
    expect(obstacle).toBe('localhost')
    expect(address).toBe(`http://127.0.0.1:${location.port}`)
    expect(pairCommand).toBe(`kontor open --url ${address}`)
  })

  it('asks on every connect, and again when a decision is refused', async () => {
    const { startPairing, usePairing, postDecision } = await load()
    await startPairing()
    expect(fetchMock).not.toHaveBeenCalled()
    subscribeSse.mock.calls[0]![0].onUp()
    await vi.waitFor(() => expect(usePairing().paired.value).toBe(false))

    fetchMock.mockImplementation(async (url: string) => url === '/api/pairing' ? json(200, { paired: true, nonce }) : json(401, {}))
    await postDecision('/api/x', {})
    await vi.waitFor(() => expect(usePairing().paired.value).toBe(true))
  })
})
