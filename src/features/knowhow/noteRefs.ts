import { computed, getCurrentScope, onScopeDispose, ref, shallowRef } from 'vue'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'

// Mirrors GET /api/obsidian/references, /note and /search in
// server/internal/api/obsidian (R11); Go cannot share these types, keep them in step by hand.
export interface NoteRef {
  path: string
  sessionId: string
  kind: 'read' | 'wrote'
  atMs: number
}

export interface NoteRefsResponse {
  configured: boolean
  refs: NoteRef[]
}

export interface VaultNote {
  path: string
  body: string
  mtimeMs: number
}

/** A note whose text matches a search; the snippet is empty when only its name does. */
export interface NoteHit {
  path: string
  snippet: string
}

// Every request books a memory.read rate-limit use (like the vault graph), so
// there is no timer: mount, window focus and a tab turning visible refetch, at
// most once per minute.
const MIN_REFETCH_MS = 60_000

/** A server without the route (404) or without a vault reads as unconfigured, not as a failure. */
export async function fetchNoteRefs(): Promise<NoteRefsResponse> {
  const res = await fetchWithRateLimitRetry('/api/obsidian/references')
  if (res.status === 404)
    return { configured: false, refs: [] }
  if (!res.ok)
    throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
  const body = await res.json() as Partial<NoteRefsResponse>
  return body.configured ? { configured: true, refs: body.refs ?? [] } : { configured: false, refs: [] }
}

export async function fetchNote(path: string): Promise<VaultNote> {
  const res = await fetchWithRateLimitRetry(`/api/obsidian/note?path=${encodeURIComponent(path)}`)
  if (!res.ok)
    throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
  return await res.json() as VaultNote
}

/** Finds notes by what they say (GET /api/obsidian/search). */
export async function searchNotes(text: string): Promise<NoteHit[]> {
  const res = await fetchWithRateLimitRetry(`/api/obsidian/search?q=${encodeURIComponent(text)}`)
  if (!res.ok)
    throw new Error(await readErrorMessage(res, `HTTP ${res.status}`))
  return (await res.json() as { hits: NoteHit[] }).hits
}

// One shared state for every consumer; the refetch triggers live while at least one is mounted.
const refs = shallowRef<NoteRef[]>([])
const configured = ref(false)
const error = ref<string | null>(null)
// True once any fetch has answered, so "not asked yet" never reads as "no vault".
const loaded = ref(false)
let users = 0
let lastFetchMs = Number.NEGATIVE_INFINITY

async function refresh(): Promise<void> {
  lastFetchMs = Date.now()
  try {
    const r = await fetchNoteRefs()
    configured.value = r.configured
    refs.value = [...r.refs].sort((a, b) => b.atMs - a.atMs)
    error.value = null
  }
  catch (err) {
    error.value = errorMessage(err)
  }
  loaded.value = true
}

function refreshIfStale(): void {
  if (Date.now() - lastFetchMs >= MIN_REFETCH_MS)
    void refresh()
}

function onVisibility(): void {
  if (document.visibilityState === 'visible')
    refreshIfStale()
}

function groupBy(key: 'path' | 'sessionId') {
  return computed(() => {
    const map = new Map<string, NoteRef[]>()
    for (const r of refs.value) {
      const list = map.get(r[key])
      if (list)
        list.push(r)
      else
        map.set(r[key], [r])
    }
    return map
  })
}

const byPath = groupBy('path')
const bySession = groupBy('sessionId')

export function useNoteRefs() {
  if (getCurrentScope()) {
    if (users++ === 0) {
      refreshIfStale()
      window.addEventListener('focus', refreshIfStale)
      document.addEventListener('visibilitychange', onVisibility)
    }
    onScopeDispose(() => {
      if (--users === 0) {
        window.removeEventListener('focus', refreshIfStale)
        document.removeEventListener('visibilitychange', onVisibility)
      }
    })
  }
  return { refs, byPath, bySession, configured, error, loaded, refresh }
}
