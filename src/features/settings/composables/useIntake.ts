import { sendDecision } from '@/composables/usePairing'

export type IntakeKind = 'mail' | 'jira'

/** Hand-kept parity with Go `Rule` in server/internal/intake/intake.go. */
export interface IntakeRuleInput {
  enabled: boolean
  kind: IntakeKind
  sourceId: string
  projectId: string
  account: string
  folder: string
  from: string
  subject: string
  everyone: boolean
  jiraProject: string
}

/** Hand-kept parity with Go `RuleView`. */
export interface IntakeRule extends IntakeRuleInput {
  id: string
  /** null until the first check noted what was there before the rule. */
  checkedAt: string | null
  error: string
  /** Too many of its tasks still wait in the backlog. */
  waiting: boolean
}

/** Hand-kept parity with Go `Source`. */
export interface IntakeSource {
  kind: IntakeKind
  id: string
  name: string
  /** Empty means every project. */
  allowedProjects: string[]
}

async function ok(res: Response): Promise<Response> {
  if (!res.ok) {
    const b = await res.json().catch(() => null)
    throw new Error(b?.error ?? `HTTP ${res.status}`)
  }
  return res
}

export async function fetchIntake(): Promise<{ rules: IntakeRule[], sources: IntakeSource[] }> {
  return (await ok(await fetch('/api/intake', { credentials: 'same-origin' }))).json()
}

/** Creates a rule, or replaces the one with this id. */
export async function saveIntakeRule(input: IntakeRuleInput, id?: string): Promise<void> {
  await ok(await (id
    ? sendDecision('PATCH', `/api/intake/rules/${id}`, input)
    : sendDecision('POST', '/api/intake/rules', input)))
}

export async function deleteIntakeRule(id: string): Promise<void> {
  await ok(await fetch(`/api/intake/rules/${id}`, { method: 'DELETE', credentials: 'same-origin' }))
}
