import { computed, getCurrentScope, onScopeDispose, ref, shallowRef } from 'vue'
import { errorMessage, readErrorMessage } from '@/utils/errorMessage'
import { fetchWithRateLimitRetry } from '@/utils/fetchWithRateLimitRetry'

// Mirrors GET /api/obsidian/references and GET /api/obsidian/note in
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

const POLL_MS = 60_000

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

// One poll shared by every consumer; it runs while at least one is mounted.
const refs = shallowRef<NoteRef[]>([])
const configured = ref(false)
const error = ref<string | null>(null)
let users = 0
let timer: ReturnType<typeof setInterval> | null = null

async function refresh(): Promise<void> {
  try {
    const r = await fetchNoteRefs()
    configured.value = r.configured
    refs.value = [...r.refs].sort((a, b) => b.atMs - a.atMs)
    error.value = null
  }
  catch (err) {
    error.value = errorMessage(err)
  }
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
      void refresh()
      timer = setInterval(() => void refresh(), POLL_MS)
    }
    onScopeDispose(() => {
      if (--users === 0 && timer) {
        clearInterval(timer)
        timer = null
      }
    })
  }
  return { refs, byPath, bySession, configured, error, refresh }
}
