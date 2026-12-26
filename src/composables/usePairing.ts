import { ref } from 'vue'
import { errorMessage } from '@/utils/errorMessage'
import { subscribeSse } from './sseConnection'
import { toast } from './useToast'

// Hand-kept parity with server/internal/pairing/pairing.go: FragmentKey, TokenHeader.
const FRAGMENT = '#pair='
const TOKEN_HEADER = 'X-Kontor-Pairing'
const STORAGE_KEY = 'kontor-pairing'
const DEFAULT_ORIGIN = 'http://127.0.0.1:13120'

/** Whether this browser may answer permission prompts; null until the server said so. Always true behind a login. */
const paired = ref<boolean | null>(null)

/** The command that pairs this very page: a pairing belongs to one address. */
const pairCommand = location.origin === DEFAULT_ORIGIN ? 'kontor open' : `kontor open --url ${location.origin}`

function headers(): Record<string, string> {
  const token = localStorage.getItem(STORAGE_KEY)
  return token ? { [TOKEN_HEADER]: token } : {}
}

async function refresh(): Promise<void> {
  try {
    const res = await fetch('/api/pairing', { headers: headers() })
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
  try {
    const res = await fetch('/api/pairing', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ code }),
    })
    const body = await res.json().catch(() => ({})) as { token?: string, error?: string }
    if (!res.ok || !body.token)
      throw new Error(body.error || `HTTP ${res.status}`)
    localStorage.setItem(STORAGE_KEY, body.token)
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
  await redeem()
  // Another tab paired this browser.
  window.addEventListener('storage', (e) => {
    if (e.key === STORAGE_KEY)
      void refresh()
  })
  // Asked again on every reconnect: a restarted server holds an agent's request
  // only once it has seen a paired browser.
  subscribeSse({ topic: 'agents', onMessage: () => {}, onUp: () => void refresh() })
}

/** POSTs a decision that only a paired browser may take. */
export async function postDecision(url: string, body: unknown): Promise<Response> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers() },
    body: JSON.stringify(body),
  })
  if (res.status === 401)
    void refresh()
  return res
}

export function usePairing() {
  return { paired, pairCommand }
}
