import type { Agent, PipelineTask } from '@/types'
import { waitsForMail } from './taskAttentionCause'

/** Query parameter of a notification's link; its value is the notification's key (Go: `notify.Message.Path`). */
export const OPEN_PARAM = 'open'
/** Event the desktop app raises on the window when its notification is clicked; `detail` is the key. */
export const OPEN_EVENT = 'kontor:open'

export type OpenPlace = 'chat' | 'plan' | 'session' | 'task'

export const OPEN_LABELS: Record<OpenPlace, string> = {
  chat: 'Open chat',
  plan: 'Review plan',
  session: 'Open session',
  task: 'Open task',
}

/** The running session that works for a task. */
export function sessionOf(task: PipelineTask, agents: readonly Agent[]): Agent | undefined {
  return agents.find(a => a.status !== 'finished' && (a.pipelineTaskId === task.id || (!!task.activeSessionId && a.sessionId === task.activeSessionId)))
}

/** Where the user answers what a task waits for; the task itself only when nothing else can take the answer. */
export function openPlaceOf(task: PipelineTask, agents: readonly Agent[]): { place: OpenPlace, agent?: Agent } {
  if (task.currentStage === 'plan_review')
    return { place: 'plan' }
  if (task.currentStage === 'backlog' && !task.hasPendingPermissions)
    return { place: 'chat' }
  if (task.latestStageRunStatus === 'failed' || task.currentStage === 'done' || task.currentStage === 'cancelled' || waitsForMail(task))
    return { place: 'task' }
  const agent = sessionOf(task, agents)
  return agent ? { place: 'session', agent } : { place: 'task' }
}

const TARGET_KEY = /^(task|failed|finished|session):(.+)$/

/** What a notification's key names, or null for one that names nothing to open. */
export function parseOpenKey(key: string): { kind: 'task' | 'session', id: string } | null {
  const [, kind, id] = TARGET_KEY.exec(key) ?? []
  return id ? { kind: kind === 'session' ? 'session' : 'task', id } : null
}

export function openKeyFromUrl(url: string): string | null {
  return new URL(url, location.origin).searchParams.get(OPEN_PARAM)
}

/** The key this page was opened with, taken out of the address so that a reload does not open it again. */
export function takeOpenKey(): string | null {
  const url = new URL(location.href)
  const key = url.searchParams.get(OPEN_PARAM)
  if (key !== null) {
    url.searchParams.delete(OPEN_PARAM)
    history.replaceState(history.state, '', url)
  }
  return key
}
