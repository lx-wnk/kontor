import type { PendingMail } from '@/composables/usePendingMails'
import type { PermissionItem } from '@/composables/usePendingPermissions'
import type { HeldQuestion, PendingCapabilityDecision, PendingPermission } from '@/sdk.generated'
import type { Agent, PermissionRequest, PipelineTask, TaskPriority } from '@/types'
import type { DetectedConfirm, DetectedQuestion } from '@/utils/askQuestionScreen'
import type { OpenPlace } from '@/utils/openTarget'
import { permissionLabel } from '@/composables/heldPermission'
import { mailboxOf, mailTitle } from '@/composables/usePendingMails'
import { projectNameFromTask } from '@/composables/usePendingPermissions'
import { answerableQuestion, attentionFor } from '@/utils/attention'
import { formatErrorState } from '@/utils/format'
import { openPlaceOf } from '@/utils/openTarget'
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
export type NextKind = 'permission' | 'blocked' | 'question' | 'dialog' | 'capability' | 'mail' | 'task_waiting' | 'plan' | 'task_failed' | 'failed' | 'finished'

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
  /** Priority of the task behind it. */
  priority?: TaskPriority
  /** The mail to send or reject, for the mail kind. */
  mail?: PendingMail
  /** What the centre puts in its headline. */
  title?: string
  /** Set when the title is what the agent wrote, so that its Markdown is applied; never for a call or a mail to approve. */
  agentText?: string
  /** For the blocked kind: the call the bridge holds open; without one the prompt or question is in the session's terminal. */
  held?: PendingPermission
  /** Why it stopped, or what the title leaves out, in words. */
  detail?: string
  /** Where opening the task's item leads. */
  opens?: OpenPlace
  /** What the server offers to do about that task; undefined leaves only opening it. */
  action?: 'resume' | 'retry'
  /** Why this one is first, shown verbatim — never a rank number. */
  why: string
}

/** Lower sorts first. Exported so a new kind has to state its place. */
export const KIND_RANK: Record<NextKind, number> = { permission: 0, blocked: 1, question: 2, dialog: 3, capability: 4, mail: 5, task_waiting: 6, plan: 7, task_failed: 8, failed: 9, finished: 10 }

/** id: the session, or the task when the task is what finished. */
export function outcomeKey(outcome: 'failed' | 'finished', id: string): string {
  return `${outcome}:${id}`
}

export const WHY: Record<NextKind, string> = {
  permission: 'First because an agent is stopped until you answer.',
  blocked: 'An agent is stopped at a permission prompt until it is answered.',
  question: 'An agent asked you something and cannot go on until you reply.',
  dialog: 'A session holds a picker open in its terminal and waits until you answer it there.',
  capability: 'A run is paused until you allow or deny this capability.',
  mail: 'An agent wrote a mail. It is sent only when you say so.',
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
  if (kind !== 'yourTurn')
    return null
  // A session that reports itself is also at rest before its first answer: after /clear, or as a fresh fork.
  const empty = agent.statusReported && !agent.conversationTurns && !agent.tokenUsage.outputTokens
  return empty ? null : 'finished'
}

function taskAction(task: PipelineTask): NextThing['action'] {
  // A refinement goes on with an answer in its chat; resuming its run does nothing for it.
  if (task.currentStage === 'backlog')
    return undefined
  const offers = (name: string) => task.availableActions?.some(a => a.action === name && a.enabled)
  if (offers('resume'))
    return 'resume'
  return offers('retry') ? 'retry' : undefined
}

function taskDetail(task: PipelineTask): string {
  if (task.currentStage === 'done')
    return task.waitReason ?? ''
  if (task.latestStageRunStatus === 'failed')
    return task.failReason ? `Failed: ${task.failReason}` : 'Failed'
  const cause = taskAttentionCause(task)
  if (!cause || cause.kind === 'blocked')
    return 'Paused until you resume it'
  return cause.title ? `${cause.label}: ${cause.title}` : cause.label
}

// A silent session with an open tool call is not listed: nothing says that a prompt is on its screen.
function blockedItem(agent: Agent): NextThing | null {
  const waiting = agent.heldPermissions ?? []
  const kind = attentionFor(agent, null)?.kind
  const terminalQuestion = kind === 'question' && !answerableQuestion(agent)
  if (!terminalQuestion && (kind !== 'permission' || (!waiting.length && !agent.awaitingTerminalPermission)))
    return null
  const base = {
    kind: 'blocked' as const,
    key: `blocked:${agent.sessionId}`,
    taskId: agent.pipelineTaskId ?? '',
    taskTitle: agent.pipelineTaskTitle || agent.projectName,
    projectName: agent.projectName,
    stage: '',
    pid: agent.pid,
    sessionId: agent.sessionId,
    why: WHY.blocked,
  }
  const held = waiting[0]
  if (held) {
    const more = waiting.length - 1
    return {
      ...base,
      // Not before the wait the session reports, so that a mark still covers the prompt once the hold ends.
      since: waiting.reduce((latest, p) => later(latest, p.requestedAt), later(held.requestedAt, agent.waitingSince)),
      held,
      title: permissionLabel(held.patternElided ? { ...held, pattern: `${held.pattern}…` } : held),
      detail: more > 0 ? `${more} more ${more === 1 ? 'call waits' : 'calls wait'} after this one.` : undefined,
    }
  }
  if (terminalQuestion)
    return { ...base, key: `question:${agent.sessionId}`, since: waitSince(agent), title: 'Question in its terminal', detail: 'Answer it in its terminal.', why: WHY.question }
  // The open tool call comes from the transcript and may be another one than the prompt's.
  const call = agent.pendingToolUse?.id === agent.terminalPermissionToolUseId ? agent.pendingToolUse : undefined
  return {
    ...base,
    since: agent.waitingSince ?? agent.terminalPermissionAt ?? agent.lastActivity,
    title: call ? (call.patternDisplay ? `${call.tool}(${call.patternDisplay})` : call.tool) : 'Permission prompt in its terminal',
    detail: call && 'Answer the permission prompt in its terminal.',
  }
}

/** When the wait on screen began; the transcript only says when the session last wrote something. */
function waitSince(agent: Agent): string {
  return agent.waitingSince ?? agent.lastActivity
}

function later(a: string, b: string | null | undefined): string {
  return b && Date.parse(b) > Date.parse(a) ? b : a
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
export function rankNextThings(items: PermissionItem[], tasks: PipelineTask[], agents: Agent[] = [], decisions: PendingCapabilityDecision[] = [], mails: readonly PendingMail[] = []): NextThing[] {
  const out: NextThing[] = []
  const blocked = agents.map(blockedItem).filter(b => b !== null)

  for (const item of items) {
    const task = tasks.find(t => t.id === item.taskId)
    // The request stands for its task, so a put-away one comes back when the run fails or its agent stops at a prompt.
    const stoppedAgain = task?.latestStageRunStatus === 'failed' ? task.needsUserSince : blocked.find(b => b.taskId === item.taskId)?.since
    for (const request of item.requests) {
      out.push({
        kind: 'permission',
        key: `permission:${request.id}`,
        since: later(request.requestedAt, stoppedAgain),
        taskId: item.taskId,
        taskTitle: item.title,
        projectName: item.projectName,
        stage: task?.currentStage ?? '',
        request,
        opens: task ? openPlaceOf(task, agents).place : 'task',
        title: request.pattern ? `${request.tool}(${request.pattern})` : request.tool,
        why: WHY.permission,
      })
    }
  }

  out.push(...blocked.filter(b => !b.taskId || !items.some(i => i.taskId === b.taskId && i.requests.length)))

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
        since: later(held.requestedAt, agent.waitingSince),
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
      since: waitSince(agent),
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
    // A held question or permission of the same session is the item that can be answered here.
    if (attentionFor(agent, null)?.kind !== 'dialog')
      continue
    out.push({
      kind: 'dialog',
      key: `dialog:${agent.sessionId}`,
      since: waitSince(agent),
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

  for (const mail of mails) {
    const task = tasks.find(t => t.id === mail.taskId)
    out.push({
      kind: 'mail',
      key: `mail:${mail.id}`,
      since: mail.requestedAt,
      taskId: mail.taskId,
      taskTitle: task?.title ?? '',
      projectName: task ? projectNameFromTask(task, agents) : '',
      stage: '',
      mail,
      title: mailTitle(mail),
      why: WHY.mail,
    })
  }

  // One stop of a task is one item: what is listed above already stands for its task.
  const listed = new Set(out.map(t => t.taskId).filter(Boolean))
  const newestJob = newestEndedJobs(tasks)
  for (const task of tasks) {
    if (listed.has(task.id) || (boardColumnOf(task.currentStage) === 'done' && !(task.currentStage === 'done' && task.needsUser)))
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
      opens: openPlaceOf(task, agents).place,
      action: plan ? undefined : taskAction(task),
      why: WHY[kind],
    })
  }

  for (const agent of agents) {
    const outcome = agentOutcome(agent)
    if (!outcome || (agent.pipelineTaskId && listed.has(agent.pipelineTaskId)))
      continue
    // The agents of a task's stages end one after the other; only the end of the task is worth a row.
    const task = tasks.find(t => t.id === agent.pipelineTaskId)
    if (task?.currentStage === 'done') {
      out.push({
        kind: 'finished',
        key: outcomeKey('finished', task.id),
        since: agent.lastActivity,
        taskId: task.id,
        taskTitle: task.title,
        projectName: projectNameFromTask(task, agents),
        stage: STAGE_LABELS.done,
        title: task.title,
        why: WHY.finished,
      })
      continue
    }
    if (task && (outcome === 'finished' || task.currentStage === 'cancelled'))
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
      agentText: outcome === 'finished' ? agent.lastOutput ?? undefined : undefined,
      why: WHY[outcome],
    })
  }

  const latest = new Map<string, NextThing>()
  for (const t of out) {
    const kept = latest.get(t.key)
    if (!kept || Date.parse(t.since) > Date.parse(kept.since))
      latest.set(t.key, t)
  }

  // Mails of one mailbox stand together, as the needs-you list folds them.
  const mailboxSince = new Map<string, number>()
  for (const mail of mails)
    mailboxSince.set(mailboxOf(mail), Math.min(mailboxSince.get(mailboxOf(mail)) ?? Infinity, Date.parse(mail.requestedAt)))

  const priorities = new Map(tasks.map(t => [t.id, t.priority]))
  for (const item of latest.values()) {
    if (item.taskId && priorities.get(item.taskId))
      item.priority = priorities.get(item.taskId)
  }

  return [...latest.values()].sort((a, b) => {
    const byKind = KIND_RANK[a.kind] - KIND_RANK[b.kind]
    if (a.mail && b.mail) {
      const [boxA, boxB] = [mailboxOf(a.mail), mailboxOf(b.mail)]
      if (boxA !== boxB)
        return mailboxSince.get(boxA)! - mailboxSince.get(boxB)! || boxA.localeCompare(boxB)
    }
    // Same kind: the longest wait first, so nothing starves behind a steady
    // trickle of newer requests.
    return byKind !== 0 ? byKind : waitedSince(a) - waitedSince(b)
  })
}

const TIMED_KINDS: ReadonlySet<NextKind> = new Set(['blocked', 'mail', 'task_waiting', 'task_failed', 'failed', 'finished'])

function waitedSince(n: NextThing): number {
  const at = n.request?.requestedAt ?? n.decision?.requestedAt ?? (TIMED_KINDS.has(n.kind) ? n.since : undefined)
  if (!at)
    return Number.MAX_SAFE_INTEGER
  const t = Date.parse(at)
  return Number.isNaN(t) ? Number.MAX_SAFE_INTEGER : t
}
