import type { PermissionItem } from '@/composables/usePendingPermissions'
import type { HeldQuestion, PendingCapabilityDecision } from '@/sdk.generated'
import type { Agent, PermissionRequest, PipelineTask } from '@/types'
import type { DetectedConfirm, DetectedQuestion } from '@/utils/askQuestionScreen'
import { projectNameFromTask } from '@/composables/usePendingPermissions'
import { attentionFor } from '@/utils/attention'
import { formatErrorState } from '@/utils/format'
import { boardColumnOf, STAGE_LABELS } from '@/utils/stageLabels'
import { taskAttentionCause } from '@/utils/taskAttentionCause'

/**
 * The one item mission control puts in the centre, and the reason it is first.
 *
 * The rule is about who is WAITING, not about how important the work is: a
 * pipeline stopped on a permission has an agent sitting idle, while a plan
 * waiting for approval costs nothing until a human looks. Ordering by
 * blocked-ness is what makes the answer explainable in one sentence, and an
 * order nobody can explain is one people stop trusting.
 */
export type NextKind = 'permission' | 'question' | 'dialog' | 'capability' | 'task_waiting' | 'plan' | 'task_failed' | 'failed' | 'finished'

export interface NextThing {
  kind: NextKind
  /** Stable identity of this item, the key the server stores marks under. */
  key: string
  /** ISO time of the event behind the item; a mark hides it only while seenThrough >= since. */
  since: string
  taskId: string
  /** The task's own words, for the plan kind and for context on both. */
  taskTitle: string
  projectName: string
  stage: string
  /** The request to resolve, for the permission kind. */
  request?: PermissionRequest
  /** The agent to answer, for the question and dialog kinds. */
  pid?: number
  sessionId?: string
  /** For the dialog kind: whether the dashboard terminal can attach (pty broker, not tmux). */
  terminalAttachable?: boolean
  /** Whichever screen that agent is holding open — one of the two, never both. */
  question?: DetectedQuestion
  /** A question the session holds open for an answer by id (ACP or hook); set instead of question. */
  heldQuestion?: HeldQuestion
  confirm?: DetectedConfirm
  decision?: PendingCapabilityDecision
  /** What the centre puts in its headline. */
  title?: string
  /** Why a pipeline task stopped, in words. */
  detail?: string
  /** What the server offers to do about that task; undefined leaves only opening it. */
  action?: 'resume' | 'retry'
  /** Why this one is first, shown verbatim — never a rank number. */
  why: string
}

/** Lower sorts first. Exported so a new kind has to state its place. */
export const KIND_RANK: Record<NextKind, number> = { permission: 0, question: 1, dialog: 2, capability: 3, task_waiting: 4, plan: 5, task_failed: 6, failed: 7, finished: 8 }

export const DOCKED_KINDS: readonly NextKind[] = (Object.keys(KIND_RANK) as NextKind[]).filter(k => k !== 'finished')

export function outcomeKey(outcome: 'failed' | 'finished', sessionId: string): string {
  return `${outcome}:${sessionId}`
}

export const WHY: Record<NextKind, string> = {
  permission: 'First because an agent is stopped until you answer.',
  question: 'An agent asked you something and cannot go on until you reply.',
  dialog: 'A session holds a picker open in its terminal and waits until you answer it there.',
  capability: 'A run is paused until you allow or deny this capability.',
  task_waiting: 'This task stopped and goes on only after you act.',
  plan: 'Waiting on your approval — nothing is running while it waits.',
  task_failed: 'This task stopped with an error. Retry it, or open it to see what went wrong.',
  failed: 'The run stopped with an error. Look at it or send the agent a new instruction.',
  finished: 'The agent finished its turn and waits for your next instruction.',
}

export function agentOutcome(agent: Agent): 'failed' | 'finished' | null {
  if (agent.status === 'finished')
    return 'finished'
  const kind = attentionFor(agent, null)?.kind
  if (kind === 'error')
    return 'failed'
  return kind === 'yourTurn' ? 'finished' : null
}

function taskAction(task: PipelineTask): NextThing['action'] {
  const offers = (name: string) => task.availableActions?.some(a => a.action === name && a.enabled)
  if (offers('resume'))
    return 'resume'
  return offers('retry') ? 'retry' : undefined
}

function taskDetail(task: PipelineTask): string {
  if (task.latestStageRunStatus === 'failed')
    return task.failReason ? `Failed: ${task.failReason}` : 'Failed'
  const cause = taskAttentionCause(task)
  if (!cause || cause.kind === 'blocked')
    return 'Paused until you resume it'
  return cause.title ? `${cause.label}: ${cause.title}` : cause.label
}

/** Creation time of the newest ended run per routine: an older failed run of the same job is history. */
function newestEndedJobs(tasks: readonly PipelineTask[]): Map<string, number> {
  const newest = new Map<string, number>()
  for (const t of tasks) {
    if (t.kind === 'job' && t.routineId && (t.currentStage === 'done' || t.latestStageRunStatus === 'failed'))
      newest.set(t.routineId, Math.max(newest.get(t.routineId) ?? 0, Date.parse(t.createdAt)))
  }
  return newest
}

/**
 * Every candidate, in the order the centre hands them over. The caller takes
 * [0] for the centre and counts the rest, so the centre can never disagree
 * with what "2 more after this" says.
 */
export function rankNextThings(items: PermissionItem[], tasks: PipelineTask[], agents: Agent[] = [], decisions: PendingCapabilityDecision[] = []): NextThing[] {
  const out: NextThing[] = []

  for (const item of items) {
    const task = tasks.find(t => t.id === item.taskId)
    for (const request of item.requests) {
      out.push({
        kind: 'permission',
        key: `permission:${request.id}`,
        since: request.requestedAt,
        taskId: item.taskId,
        taskTitle: item.title,
        projectName: item.projectName,
        stage: task?.currentStage ?? '',
        request,
        title: request.pattern ? `${request.tool}(${request.pattern})` : request.tool,
        why: WHY.permission,
      })
    }
  }

  // An agent holding a question on its terminal is as stopped as one holding a
  // permission — it ranks below only because a permission blocks a tool call
  // already in flight. Both screens count: a multi-question flow ends on the
  // review/submit screen, and leaving that out would let the centre fall silent
  // at the last step of the very flow it surfaced.
  for (const agent of agents) {
    const held = agent.heldQuestion
    if (held) {
      out.push({
        kind: 'question',
        key: `question:${agent.sessionId}`,
        since: held.requestedAt,
        sessionId: agent.sessionId,
        taskId: agent.pipelineTaskId ?? '',
        taskTitle: agent.pipelineTaskTitle || agent.projectName,
        projectName: agent.projectName,
        stage: '',
        pid: agent.pid,
        heldQuestion: held,
        title: held.questions[0]?.question ?? 'Question',
        why: WHY.question,
      })
      continue
    }
    const screen = agent.pendingQuestion ?? agent.pendingConfirm
    if (!screen)
      continue
    out.push({
      kind: 'question',
      key: `question:${agent.sessionId}`,
      since: agent.lastActivity,
      sessionId: agent.sessionId,
      taskId: agent.pipelineTaskId ?? '',
      taskTitle: agent.projectName,
      projectName: agent.projectName,
      stage: '',
      pid: agent.pid,
      question: agent.pendingQuestion ?? undefined,
      confirm: agent.pendingConfirm ?? undefined,
      title: agent.pendingQuestion?.question ?? 'Ready to submit?',
      why: WHY.question,
    })
  }

  for (const agent of agents) {
    if (!agent.awaitingTerminalDialog)
      continue
    out.push({
      kind: 'dialog',
      key: `dialog:${agent.sessionId}`,
      since: agent.lastActivity,
      sessionId: agent.sessionId,
      taskId: agent.pipelineTaskId ?? '',
      taskTitle: agent.projectName,
      projectName: agent.projectName,
      stage: '',
      pid: agent.pid,
      terminalAttachable: agent.terminalAttachable ?? false,
      title: 'A dialog is open in this session\'s terminal',
      why: WHY.dialog,
    })
  }

  for (const decision of decisions) {
    out.push({
      kind: 'capability',
      key: `capability:${decision.id}`,
      since: decision.requestedAt,
      taskId: '',
      taskTitle: '',
      projectName: '',
      stage: '',
      decision,
      why: WHY.capability,
    })
  }

  // One stop of a task is one item: what is listed above already stands for its task.
  const listed = new Set(out.map(t => t.taskId).filter(Boolean))
  const newestJob = newestEndedJobs(tasks)
  for (const task of tasks) {
    if (listed.has(task.id) || boardColumnOf(task.currentStage) === 'done')
      continue
    const cause = taskAttentionCause(task)?.kind
    const plan = cause === 'plan_approval'
    // Blocked and rate-limited tasks go on by themselves; one with an unsatisfiable dependency never does.
    if (!plan && !task.needsUser && cause !== 'unsatisfiable')
      continue
    const failed = task.latestStageRunStatus === 'failed'
    if (failed && task.kind === 'job' && task.routineId && Date.parse(task.createdAt) < (newestJob.get(task.routineId) ?? 0))
      continue
    listed.add(task.id)
    const kind = plan ? 'plan' : failed ? 'task_failed' : 'task_waiting'
    out.push({
      kind,
      key: `${plan ? 'plan' : 'task'}:${task.id}`,
      since: task.needsUserSince ?? task.updatedAt,
      taskId: task.id,
      taskTitle: task.title,
      projectName: projectNameFromTask(task, agents),
      stage: task.kind === 'job' ? 'Scheduled run' : STAGE_LABELS[task.currentStage],
      title: task.title,
      detail: taskDetail(task),
      action: plan ? undefined : taskAction(task),
      why: WHY[kind],
    })
  }

  for (const agent of agents) {
    const outcome = agentOutcome(agent)
    if (!outcome || (agent.pipelineTaskId && listed.has(agent.pipelineTaskId)))
      continue
    out.push({
      kind: outcome,
      key: outcomeKey(outcome, agent.sessionId),
      since: agent.lastActivity,
      taskId: agent.pipelineTaskId ?? '',
      taskTitle: agent.projectName,
      projectName: agent.projectName,
      stage: '',
      pid: agent.pid,
      sessionId: agent.sessionId,
      title: outcome === 'failed' ? (agent.errorState ? formatErrorState(agent.errorState) : 'Run failed') : (agent.lastOutput ?? 'Finished'),
      why: WHY[outcome],
    })
  }

  const latest = new Map<string, NextThing>()
  for (const t of out) {
    const kept = latest.get(t.key)
    if (!kept || Date.parse(t.since) > Date.parse(kept.since))
      latest.set(t.key, t)
  }

  return [...latest.values()].sort((a, b) => {
    const byKind = KIND_RANK[a.kind] - KIND_RANK[b.kind]
    // Same kind: the longest wait first, so nothing starves behind a steady
    // trickle of newer requests.
    return byKind !== 0 ? byKind : waitedSince(a) - waitedSince(b)
  })
}

const TIMED_KINDS: ReadonlySet<NextKind> = new Set(['task_waiting', 'task_failed', 'failed', 'finished'])

function waitedSince(n: NextThing): number {
  const at = n.request?.requestedAt ?? n.decision?.requestedAt ?? (TIMED_KINDS.has(n.kind) ? n.since : undefined)
  if (!at)
    return Number.MAX_SAFE_INTEGER
  const t = Date.parse(at)
  return Number.isNaN(t) ? Number.MAX_SAFE_INTEGER : t
}
