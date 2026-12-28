import type { AgentWaitReason } from '../sdk.generated'
import type { AgentStatus, PipelineStage, StageRunStatus } from '../types'

export type ChipTone = 'success' | 'warning' | 'danger' | 'info' | 'neutral' | 'accent'

export type AgentDisplayStatus = AgentStatus | 'working' | 'replied' | `waits_${AgentWaitReason}`

/**
 * The status the UI shows for an agent: what the session reports to wait for,
 * then its live turn state (`working`, server/internal/merger), then the
 * time-bucketed status the server sends, so the badge and any grouping stay in
 * agreement about the same agent. 'active' without an open turn means the agent has just
 * answered and it is the user's turn.
 */
export function agentDisplayStatus(agent: { status: AgentStatus, working: boolean, waitingFor?: AgentWaitReason }): AgentDisplayStatus {
  if (agent.waitingFor)
    return `waits_${agent.waitingFor}`
  if (agent.working)
    return 'working'
  return agent.status === 'active' ? 'replied' : agent.status
}

export function stageTone(stage: PipelineStage | string): ChipTone {
  switch (stage) {
    case 'done': return 'success'
    case 'cancelled': return 'danger'
    case 'on_hold': return 'warning'
    case 'implementation': return 'info'
    default: return 'neutral'
  }
}

export const RUN_STATUS_LABELS: Record<StageRunStatus, string> = {
  pending: 'Pending',
  running: 'Running',
  awaiting_user: 'Waiting',
  on_hold: 'On Hold',
  done: 'Done',
  failed: 'Failed',
  requeued: 'Requeued',
  rate_limited: 'Paused: Usage Limit',
  cancelled: 'Cancelled',
}

export function runStatusLabel(status: StageRunStatus): string {
  return RUN_STATUS_LABELS[status] ?? status
}

export function runStatusTone(status: StageRunStatus | string): ChipTone {
  switch (status) {
    case 'running': return 'info'
    case 'done': return 'success'
    case 'failed': return 'danger'
    case 'on_hold':
    case 'awaiting_user':
    case 'rate_limited': return 'warning'
    default: return 'neutral'
  }
}

export function agentStatusTone(status: string): ChipTone {
  switch (status) {
    case 'active': return 'success'
    case 'working': return 'info'
    case 'replied': return 'accent'
    case 'waiting':
    case 'waits_permission':
    case 'waits_question':
    case 'waits_terminal': return 'warning'
    case 'error': return 'danger'
    case 'completed': return 'success'
    case 'finished': return 'neutral'
    default: return 'neutral'
  }
}

/** Maps an agent/badge status string to a human-readable display label (SSOT, UX-016). */
export function statusLabel(status: string): string {
  switch (status) {
    case 'active': return 'Active'
    case 'working': return 'Working'
    case 'replied': return 'Replied'
    case 'waits_permission': return 'Waits for a permission'
    case 'waits_question': return 'Waits for an answer'
    case 'waits_terminal': return 'Waits in the terminal'
    // 'waiting' without a reason means 30s-5min since last activity (server/internal/merger/
    // merger.go CalculateStatus) — the agent is alive and recently active. "Waiting"
    // read as "waiting for you", colliding with the needs-you band's meaning.
    case 'waiting': return 'Quiet'
    case 'idle': return 'Idle'
    case 'finished': return 'Finished'
    case 'completed': return 'Completed'
    case 'error': return 'Error'
    case 'info': return 'Info'
    default: return status
  }
}
