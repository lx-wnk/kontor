import type { AnswerIntent } from './answerKeys'

/**
 * Send a human's answer to whatever screen an agent's terminal is holding open.
 *
 * One route and one payload shape for every place that answers — the needs-you
 * band and mission control both call this. A second copy is a second thing to
 * keep in step with the server when the contract moves.
 */
export async function sendQuestionAnswer(pid: number, intent: AnswerIntent): Promise<void> {
  const res = await fetch(`/api/agents/${pid}/answer-question`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(intent),
  })
  if (!res.ok)
    throw new Error(`HTTP ${res.status}`)
}

/**
 * A reply to a held AskUserQuestion call (agent.heldQuestion): one answer per
 * question, in order. Hand-kept parity with Go `heldquestion.Outcome`
 * (server/internal/heldquestion/broker.go).
 */
export interface HeldQuestionOutcome {
  action: 'answer' | 'skip'
  answers?: { picks?: string[], custom?: string }[]
}

/** Thrown when the question was answered, lapsed or withdrawn before this reply arrived. */
export class QuestionGoneError extends Error {}

export async function sendHeldQuestionAnswer(id: string, outcome: HeldQuestionOutcome): Promise<void> {
  const res = await fetch(`/api/questions/${encodeURIComponent(id)}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(outcome),
  })
  if (res.status === 409)
    throw new QuestionGoneError('That question was already answered or is no longer waiting')
  if (!res.ok)
    throw new Error(`HTTP ${res.status}`)
}
