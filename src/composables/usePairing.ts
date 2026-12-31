import type { Pairing } from './pairingStore'
import { ref } from 'vue'
import { errorMessage } from '@/utils/errorMessage'
import { loadPairing, savePairing } from './pairingStore'
import { subscribeSse } from './sseConnection'
import { toast } from './useToast'

// Hand-kept parity with server/internal/pairing/pairing.go: FragmentKey, ProofHeader, Paired (what a proof covers).
const FRAGMENT = '#pair='
const PROOF_HEADER = 'X-Kontor-Pairing'
const PAIRING_URL = '/api/pairing'
const DEFAULT_ORIGIN = 'http://127.0.0.1:13120'

/** Whether this browser may answer permission prompts; null until the server said so. Always true behind a login. */
const paired = ref<boolean | null>(null)

/** Kontor's address without "localhost", under which nothing is ever paired: another program can answer for it. */
const address = location.origin.replace('//localhost', '//127.0.0.1')

/** The command that pairs a browser with this Kontor. */
const pairCommand = address === DEFAULT_ORIGIN ? 'kontor open' : `kontor open --url ${address}`

/** Why this page cannot be paired at all. Browsers sign only over https or on a loopback address. */
const obstacle = address !== location.origin ? 'localhost' : window.isSecureContext ? null : 'insecure'

/** For a browser that stores nothing: paired as long as the page is open. */
let unstored: Pairing | null = null

// Other tabs of this browser learn that it was paired.
const channel = new BroadcastChannel('kontor-pairing')
channel.onmessage = () => void refresh()

/**
 * Proves the pairing for exactly one request. Another program can hold Kontor's
 * port while Kontor is down, and this page keeps talking to it, so the key never
 * leaves the browser and a proof is worth nothing to another run of Kontor.
 */
async function proof(method: string, url: string, body: string): Promise<Record<string, string>> {
  const pairing = await loadPairing().catch(() => null) ?? unstored
  if (!pairing)
    return {}
  const { nonce } = await (await fetch(PAIRING_URL)).json() as { nonce: string }
  const signature = await crypto.subtle.sign('HMAC', pairing.key, new TextEncoder().encode(`proof|${nonce}\n${method} ${url}\n${body}`))
  const hex = Array.from(new Uint8Array(signature), b => b.toString(16).padStart(2, '0')).join('')
  return { [PROOF_HEADER]: `${pairing.id}.${hex}` }
}

async function refresh(): Promise<void> {
  try {
    const res = await fetch(PAIRING_URL, { headers: await proof('GET', PAIRING_URL, '') })
    if (res.ok)
      paired.value = (await res.json() as { paired: boolean }).paired
  }
  catch {
    // Keeps the last answer; the stream's next reconnect asks again.
  }
}

/** Swaps the one-time code `kontor open` put into the address for a pairing. */
async function redeem(): Promise<void> {
  if (!location.hash.startsWith(FRAGMENT))
    return
  const code = location.hash.slice(FRAGMENT.length)
  // First of all, so the code is neither in the history nor redeemed again by a reload.
  history.replaceState(history.state, '', location.pathname + location.search)
  if (!window.isSecureContext) {
    toast.error('This browser could not be paired: that needs https, or Kontor opened as 127.0.0.1 on its own machine.')
    return
  }
  try {
    const res = await fetch(PAIRING_URL, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code }),
    })
    const body = await res.json().catch(() => ({})) as { pairing?: string, key?: string, error?: string }
    if (!res.ok || !body.pairing || !body.key)
      throw new Error(body.error || `HTTP ${res.status}`)
    const key = await crypto.subtle.importKey('raw', new TextEncoder().encode(body.key), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign'])
    unstored = { id: body.pairing, key }
    await savePairing(unstored).catch(() => {})
    channel.postMessage(null)
    paired.value = true
  }
  catch (e) {
    toast.error(`This browser could not be paired: ${errorMessage(e, 'unknown error')}. Run ${pairCommand} again.`)
  }
}

let started = false

/** Call once the user is known to be logged in, or no login is needed. */
export async function startPairing(): Promise<void> {
  if (started)
    return
  started = true
  // A link opened in a tab that already shows Kontor only changes the hash; the page does not load again.
  window.addEventListener('hashchange', () => void redeem())
  await redeem()
  // Asked again on every reconnect: a restarted server holds an agent's request
  // only once it has seen a paired browser.
  subscribeSse({ topic: 'agents', onMessage: () => {}, onUp: () => void refresh() })
}

/** Sends a change that only a paired browser may make. */
export async function sendDecision(method: 'POST' | 'PATCH', url: string, body: unknown): Promise<Response> {
  const text = JSON.stringify(body)
  const res = await fetch(url, {
    method,
    headers: { 'Content-Type': 'application/json', ...await proof(method, url, text) },
    body: text,
  })
  if (res.status === 401)
    void refresh()
  return res
}

export const postDecision = (url: string, body: unknown) => sendDecision('POST', url, body)

export function usePairing() {
  return { paired, pairCommand, address, obstacle }
}
