import { ref } from 'vue'

// The browser remembers that code Kontor did not ship is about to run, and
// forgets it once the page has stayed responsive for a while. A mark left over
// from an earlier start means that start hung or crashed.
const KEY = 'kontor-own-code-start'
export const WATCH_MS = 5000

/** Why this page runs without own tiles and plugin add-ons; null when it runs with them. */
export type SafeStart = 'asked' | 'stuck' | null

function read(): SafeStart {
  if (new URLSearchParams(location.search).has('safe'))
    return 'asked'
  const started = Number(localStorage.getItem(KEY))
  // A younger mark belongs to another tab that is starting right now.
  return started && Date.now() - started > WATCH_MS ? 'stuck' : null
}

export const safeStart = ref<SafeStart>(read())

const forget = () => localStorage.removeItem(KEY)
let timer: ReturnType<typeof setTimeout> | undefined

/** Call right before own tiles or plugin add-ons run. */
export function ownCodeStarts(): void {
  localStorage.setItem(KEY, String(Date.now()))
  clearTimeout(timer)
  timer = setTimeout(forget, WATCH_MS)
  window.addEventListener('pagehide', forget, { once: true })
}

/** Starts the page again, with own tiles and plugin add-ons. */
export function leaveSafeStart(): void {
  forget()
  const url = new URL(location.href)
  if (url.searchParams.has('safe')) {
    url.searchParams.delete('safe')
    location.replace(url)
  }
  else {
    location.reload()
  }
}
