import type { PipelineTask } from '@/types'
import type { ChipTone } from '@/utils/statusColors'

export type CauseKind
  = | 'permission'
    | 'plan_approval'
    | 'needs_input'
    | 'usage_limit'
    | 'unsatisfiable'
    | 'blocked'

export interface AttentionCause {
  kind: CauseKind
  label: string
  tone: ChipTone
  title?: string
}

/** The refinement assistant is working: the run waits for the user all through the refinement, the user for nothing. */
export function isRefining(task: PipelineTask): boolean {
  return task.currentStage === 'backlog' && task.refineStatus === 'refining'
}

/** Hand-kept parity with `WaitReason` in server/internal/mailapproval/service.go. */
const MAIL_WAIT_REASON = 'Awaiting mail approval'

/** The agent asked to send a mail and ended its turn; the task goes on once every mail is decided. */
export function waitsForMail(task: PipelineTask): boolean {
  return task.latestStageRunStatus === 'awaiting_user' && task.waitReason === MAIL_WAIT_REASON
}

/**
 * Determine the single most important attention cause for a pipeline task.
 * Fixed precedence: permission > plan_approval > needs_input > usage_limit > unsatisfiable > blocked.
 * Returns null when no cause applies.
 */
export function taskAttentionCause(task: PipelineTask): AttentionCause | null {
  // 1. Real pending permission request — agent is stopped.
  if (task.hasPendingPermissions) {
    return { kind: 'permission', label: 'Needs permission', tone: 'warning' }
  }

  // 2. Plan awaiting human approval.
  if (task.latestStageRunStatus === 'awaiting_user' && task.currentStage === 'plan_review') {
    return { kind: 'plan_approval', label: 'Plan awaiting approval', tone: 'info' }
  }

  if (waitsForMail(task))
    return { kind: 'needs_input', label: 'Mail to approve', tone: 'warning' }

  // 3. Any other awaiting_user — generic "needs input". A refinement needs no stage run to wait for its answer.
  const waits = task.latestStageRunStatus === 'awaiting_user' || (task.currentStage === 'backlog' && task.needsUser)
  if (waits && !isRefining(task)) {
    return {
      kind: 'needs_input',
      label: 'Needs input',
      tone: 'warning',
      title: task.waitReason ?? undefined,
    }
  }

  // 4. Rate limited — usage limit hit.
  if (task.latestStageRunStatus === 'rate_limited') {
    let label = 'Paused: usage limit'
    if (task.nextRetryAt) {
      const d = new Date(task.nextRetryAt)
      if (!Number.isNaN(d.getTime())) {
        label = `Paused: usage limit — resets ${d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}`
      }
    }
    return { kind: 'usage_limit', label, tone: 'warning' }
  }

  // 5. Unsatisfiable dependency — upstream is terminal but wrong stage.
  if (task.isUnsatisfiable) {
    // Pick the entry tagged as unsatisfiable so a mixed list can't name a still-running dep.
    const entry = task.blockingUpstreams?.find(u => u.unsatisfiable)
    if (entry) {
      return {
        kind: 'unsatisfiable',
        label: `Unsatisfiable: ${entry.slug} (${entry.stage})`,
        tone: 'warning',
      }
    }
    // Fallback when the list is empty (e.g. upstream was deleted and couldn't be resolved).
    return { kind: 'unsatisfiable', label: 'Unsatisfiable dependency', tone: 'warning' }
  }

  // 6. Blocked by dependency — upstream still in progress.
  if (task.isBlocked) {
    if (task.blockingUpstreams?.length) {
      const parts = task.blockingUpstreams.map(u => `${u.slug} (${u.stage})`)
      return {
        kind: 'blocked',
        label: `Waiting for: ${parts.join(', ')}`,
        tone: 'neutral',
      }
    }
    // Fallback when the list is empty (resolve error — upstream couldn't be looked up).
    return { kind: 'blocked', label: 'Blocked by dependency', tone: 'neutral' }
  }

  return null
}
