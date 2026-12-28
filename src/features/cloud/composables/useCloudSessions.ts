import { useEventListener } from '@vueuse/core'
import { onUnmounted, ref, shallowRef } from 'vue'
import { createSseResource } from '../../../composables/useSseResource'
import { useVisibilityPolling } from '../../../composables/useVisibilityPolling'
import { errorMessage } from '../../../utils/errorMessage'

export type CloudSessionOrigin = 'started' | 'imported' | 'routine'

export interface CloudSessionView {
  id: string
  sessionId: string
  url: string
  spawnerId: string
  title: string
  origin: CloudSessionOrigin
  lastMessage: string
  lastMessageAt: string | null
  lastError: string
  createdAt: string
  updatedAt: string
}

export interface CloudAccountAuth {
  loggedIn: boolean
  authMethod: string
  apiProvider: string
  subscriptionType: string
}

export interface CloudAccount {
  configDir: string
  spawners: { id: string, name: string }[]
  auth: CloudAccountAuth | null
  ready: boolean
  loginHint: string
  error?: string
  /** Set when error is a known one; Go `errorCode` in accounts.go. */
  errorCode?: CloudAccountErrorCode
}

/** Go `errorCodeClaudeNotFound`: the server could not find the claude CLI. */
export type CloudAccountErrorCode = 'claude_not_found'

export interface CloudSessionEvent {
  type: 'cloud_session_created' | 'cloud_session_updated' | 'cloud_session_deleted'
  cloudSessionId: string
  payload?: unknown
}

export interface ImportCloudSessionInput {
  spawnerId: string
  url: string
  title?: string
}

export interface StartCloudSessionInput {
  spawnerId: string
  folderId: string
  description: string
}

const sessions = shallowRef<CloudSessionView[]>([])
const isLoading = ref(true)
const error = ref<string | null>(null)

async function fetchSessions(): Promise<void> {
  try {
    const res = await fetch('/api/cloud-sessions')
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    sessions.value = await res.json() as CloudSessionView[]
    error.value = null
  }
  catch (err) {
    error.value = errorMessage(err)
  }
  isLoading.value = false
}

function applyEvent(event: CloudSessionEvent): void {
  switch (event.type) {
    case 'cloud_session_created': {
      const session = event.payload as CloudSessionView
      if (session && !sessions.value.some(s => s.id === session.id))
        sessions.value = [session, ...sessions.value]
      break
    }
    case 'cloud_session_updated': {
      const session = event.payload as CloudSessionView
      if (session)
        sessions.value = sessions.value.map(s => s.id === session.id ? session : s)
      break
    }
    case 'cloud_session_deleted': {
      sessions.value = sessions.value.filter(s => s.id !== event.cloudSessionId)
      break
    }
  }
}

export function upsertSession(session: CloudSessionView): CloudSessionView {
  sessions.value = sessions.value.some(s => s.id === session.id)
    ? sessions.value.map(s => s.id === session.id ? session : s)
    : [session, ...sessions.value]
  return session
}

function handleSseMessage(data: string): void {
  try {
    applyEvent(JSON.parse(data) as CloudSessionEvent)
  }
  catch {
    // ignore malformed messages
  }
}

const sse = createSseResource({
  topic: 'cloud-sessions',
  fetchInitial: fetchSessions,
  onMessage: handleSseMessage,
})

interface ErrorBody {
  error?: string
  mayHaveStarted?: boolean
  url?: string
}

export class StartUnconfirmedError extends Error {
  readonly mayHaveStarted = true

  constructor(message: string, readonly url?: string) {
    super(message)
    this.name = 'StartUnconfirmedError'
  }
}

function readErrorBody(res: Response): Promise<ErrorBody> {
  return res.json().catch(() => ({})) as Promise<ErrorBody>
}

// Surfaces the server's `{error}` text so the view can show it verbatim.
async function throwServerError(res: Response): Promise<never> {
  const body = await readErrorBody(res)
  throw new Error(body.error || `HTTP ${res.status}`)
}

async function throwStartError(res: Response): Promise<never> {
  const body = await readErrorBody(res)
  if (res.status === 502 && body.mayHaveStarted === true)
    throw new StartUnconfirmedError(body.error || 'The session may have started; check claude.ai before starting again', body.url)
  throw new Error(body.error || `HTTP ${res.status}`)
}

async function postJson(url: string, body: unknown, fail = throwServerError): Promise<CloudSessionView> {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok)
    return fail(res)
  return res.json() as Promise<CloudSessionView>
}

export function importSession(input: ImportCloudSessionInput): Promise<CloudSessionView> {
  return postJson('/api/cloud-sessions/import', input).then(upsertSession)
}

export function startSession(input: StartCloudSessionInput): Promise<CloudSessionView> {
  return postJson('/api/cloud-sessions', input, throwStartError).then(upsertSession)
}

export function sendMessage(id: string, text: string): Promise<CloudSessionView> {
  return postJson(`/api/cloud-sessions/${id}/messages`, { text }).then(upsertSession)
}

export async function removeSession(id: string): Promise<void> {
  const res = await fetch(`/api/cloud-sessions/${id}`, { method: 'DELETE' })
  if (!res.ok)
    await throwServerError(res)
}

export function useCloudSessions(options?: { autoStart?: boolean }) {
  // Only a caller that raised the shared subscriber count may lower it.
  if (options?.autoStart !== false) {
    sse.startStream()
    onUnmounted(sse.stopStream)
  }

  return {
    sessions,
    isLoading,
    error,
    refetch: fetchSessions,
    startStream: sse.startStream,
  }
}

const accounts = shallowRef<CloudAccount[]>([])
const accountsLoading = ref(true)
const accountsError = ref<string | null>(null)

async function fetchAccounts(url: string): Promise<void> {
  try {
    const res = await fetch(url)
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    accounts.value = await res.json() as CloudAccount[]
    accountsError.value = null
  }
  catch (err) {
    accountsError.value = errorMessage(err)
  }
  accountsLoading.value = false
}

export function useCloudAccounts() {
  void fetchAccounts('/api/cloud-accounts')

  return {
    accounts,
    isLoading: accountsLoading,
    error: accountsError,
    refetch: () => fetchAccounts('/api/cloud-accounts'),
    refresh: () => fetchAccounts('/api/cloud-accounts?refresh=1'),
  }
}

// Hand-kept parity with Go cloud.RemoteSession (server/internal/cloud/list.go).
export interface RemoteCloudSession {
  id: string
  url: string
  title: string
  status: string
  // 'bridge' is a Remote Control session on someone's computer.
  environmentKind: string
  connectionStatus: string
  lifecycleStatus: string
  workerStatus: string
  origin: string
  repository: string
  branch: string
  model: string
  lastEventAt: string
  updatedAt: string
  createdAt: string
  unread: boolean
  pinned: boolean
  /** The Kontor project it belongs to. */
  projectId?: string
  /** That project's name, or the folder's for a Remote Control session of this computer outside every project. */
  projectName?: string
}

// Hand-kept parity with Go remoteAccountView (server/internal/api/cloudsessions/accounts.go).
export interface RemoteCloudAccount {
  configDir: string
  sessions: RemoteCloudSession[]
  more: boolean
  error?: string
  errorCode?: CloudAccountErrorCode
}

const remoteAccounts = shallowRef<RemoteCloudAccount[]>([])
const remoteLoading = ref(false)
// True once any fetch has finished, so a caller can tell "not asked yet" from "asked, nothing there".
const remoteLoaded = ref(false)
const remoteError = ref<string | null>(null)
const showArchived = ref(false)

async function fetchRemote(refresh = false): Promise<void> {
  remoteLoading.value = true
  const query = new URLSearchParams()
  if (showArchived.value)
    query.set('archived', '1')
  if (refresh)
    query.set('refresh', '1')
  try {
    const res = await fetch(`/api/cloud-accounts/sessions${query.size ? `?${query}` : ''}`)
    if (!res.ok)
      throw new Error(`HTTP ${res.status}`)
    remoteAccounts.value = await res.json() as RemoteCloudAccount[]
    remoteError.value = null
  }
  catch (err) {
    remoteError.value = errorMessage(err)
  }
  remoteLoading.value = false
  remoteLoaded.value = true
}

// The server caches the claude.ai list for 30 s (listCacheTTL), so polling faster gains nothing.
export const REMOTE_POLL_MS = 30_000

// Every cloud session claude.ai serves each account, Remote Control included.
// Untracked sessions have no stream: the caller's component polls while mounted
// and visible, and refetches when the window regains focus.
export function useRemoteCloudSessions() {
  const poll = () => (remoteLoading.value ? undefined : fetchRemote())
  useVisibilityPolling(poll, REMOTE_POLL_MS)
  useEventListener(window, 'focus', poll)

  return {
    accounts: remoteAccounts,
    isLoading: remoteLoading,
    loaded: remoteLoaded,
    error: remoteError,
    showArchived,
    refetch: () => fetchRemote(),
    refresh: () => fetchRemote(true),
  }
}
