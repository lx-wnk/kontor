import type { AvailableAction, PipelineTask } from '@/types'
import { STAGE_LABELS } from '@/utils/stageLabels'
import { isRefining, taskAttentionCause, waitsForMail } from '@/utils/taskAttentionCause'

export interface NextStep {
  /** `waiting` and `failed` need the user; in the other two nothing has to be done. */
  tone: 'waiting' | 'failed' | 'running' | 'idle'
  headline: string
  detail?: string
  /** The step to take, then at most one alternative: `chat`, `plan` and `session` open that place, the rest are the server's actions. */
  buttons: string[]
}

export interface StepContext {
  /** Permission requests that wait for an answer. */
  pending: number
  /** Mails that wait for the user's approval. */
  mails: number
  /** Whether that number is known. */
  mailsKnown: boolean
  /** The task's agent is running, so there is a session to open. */
  hasSession: boolean
  readyToApprove: boolean
  runError: string | null
  /** The orchestrator starts the stage again by itself. */
  retryQueued: boolean
}

/** What happens with a task next, and the one button for it. Finished tasks have TaskOutcomeBar instead. */
export function nextStepOf(task: PipelineTask, ctx: StepContext): NextStep {
  const stage = STAGE_LABELS[task.currentStage] ?? task.currentStage
  const status = task.latestStageRunStatus
  const offered = task.availableActions?.filter(a => a.enabled) ?? []
  const offers = (action: string) => offered.some(a => a.action === action) ? [action] : []
  const session = ctx.hasSession ? ['session'] : []

  if (ctx.pending > 0 || task.hasPendingPermissions) {
    return {
      tone: 'waiting',
      headline: ctx.pending === 1 ? 'The agent asks for a permission' : `The agent asks for ${ctx.pending || 'several'} permissions`,
      detail: 'It goes on once you have answered.',
      buttons: [],
    }
  }
  if (ctx.mails > 0) {
    return {
      tone: 'waiting',
      headline: ctx.mails === 1 ? 'A mail waits for your approval' : `${ctx.mails} mails wait for your approval`,
      detail: 'The agent goes on once you have decided.',
      buttons: [],
    }
  }
  if (waitsForMail(task)) {
    return ctx.mailsKnown
      ? { tone: 'idle', headline: 'The mail is decided', detail: 'The agent is told shortly and goes on by itself.', buttons: [] }
      : { tone: 'waiting', headline: 'A mail waits for your approval', detail: 'It could not be loaded yet.', buttons: [] }
  }
  if (task.currentStage === 'plan_review')
    return { tone: 'waiting', headline: 'The plan waits for your approval', buttons: ['plan'] }
  if (task.currentStage === 'backlog') {
    if (isRefining(task))
      return { tone: 'running', headline: 'The refinement assistant is working', detail: 'You are needed again once it has answered.', buttons: ['chat'] }
    if (ctx.readyToApprove)
      return { tone: 'waiting', headline: 'The spec is ready for your approval', detail: 'After that the task can start.', buttons: ['approve_spec', 'chat'] }
    if (task.refineStatus === 'failed')
      return { tone: 'failed', headline: 'The refinement stopped with an error', detail: task.refineError ?? undefined, buttons: ['chat'] }
    if (task.refineStatus === 'draft_ready')
      return { tone: 'waiting', headline: 'The refinement assistant waits for your answer', buttons: ['chat'] }
    return { tone: 'waiting', headline: 'This task needs a refinement first', detail: 'Tell the assistant in the chat what you want.', buttons: ['chat'] }
  }

  const cause = taskAttentionCause(task)
  if (ctx.retryQueued || cause?.kind === 'usage_limit')
    return { tone: 'idle', headline: cause?.kind === 'usage_limit' ? cause.label : `${stage} starts again shortly`, detail: 'Nothing to do: it goes on by itself.', buttons: [] }
  if (status === 'failed')
    return { tone: 'failed', headline: `${stage} failed`, detail: task.failReason || ctx.runError || undefined, buttons: offers('retry') }
  if (task.currentStage === 'on_hold' || status === 'on_hold')
    return { tone: 'waiting', headline: 'On hold', detail: 'It goes on once you resume it.', buttons: offers('resume') }
  if (status === 'awaiting_user')
    return { tone: 'waiting', headline: `${stage} waits for your input`, detail: task.waitReason ?? undefined, buttons: [...session, ...offers('resume')] }
  if (cause?.kind === 'unsatisfiable')
    return { tone: 'waiting', headline: cause.label, detail: 'It can never start like this. Remove the dependency under Details, or cancel the task.', buttons: [] }
  if (cause?.kind === 'blocked')
    return { tone: 'idle', headline: cause.label, detail: 'It starts by itself after that.', buttons: [] }
  if (status === 'running' && task.checkRunning)
    return { tone: 'running', headline: 'Kontor runs the project check', detail: 'The agent is done. The review starts once the check passes.', buttons: [] }
  if (status === 'running' && task.tryRunning)
    return { tone: 'running', headline: 'Kontor starts the app', detail: 'The agent is done. The review starts once there is a picture, or none can be taken.', buttons: [] }
  if (status === 'running')
    return { tone: 'running', headline: `${stage} is running`, detail: 'Nothing to do right now.', buttons: session }
  if (status === 'pending')
    return { tone: 'idle', headline: `${stage} is queued`, detail: 'It starts as soon as a slot is free.', buttons: [] }
  return {
    tone: 'waiting',
    headline: status === 'done' ? `${stage} is done` : 'Ready for the next stage',
    buttons: offers('advance'),
  }
}

/** What the server offers besides the step's buttons, for the menu. */
export function otherActions(task: PipelineTask, step: NextStep): AvailableAction[] {
  // Older payloads have no list; stopping the task always works.
  const all: AvailableAction[] = task.availableActions ?? [{ action: 'cancel', enabled: true, primary: false }]
  return all.filter(a => a.enabled
    && !step.buttons.includes(a.action)
    // Each has its own place: the step's button, the requests above it, the chat.
    && a.action !== 'approve_spec'
    && a.action !== 'approve_all_pending'
    && !(task.currentStage === 'backlog' && a.action === 'resume'))
}
