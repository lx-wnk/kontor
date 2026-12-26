import type { TaskAutonomy, TaskPriority } from '../types'

// `satisfies` rather than deriving the unions from these arrays: autonomy and
// priority are wire fields, so the contract has to own the type and the dropdown
// has to prove it covers it. Deriving the other way round would let hiding an
// option silently narrow PipelineTask, with nothing failing to compile.
// (utils/agentGroup.ts derives its unions from the arrays on purpose — AgentSort
// and AgentGroup are client-only view state, never sent to or from the server.)
export const TASK_PRIORITY_OPTIONS = [
  { value: 'high', label: 'High' },
  { value: 'medium', label: 'Medium' },
  { value: 'low', label: 'Low' },
] as const satisfies readonly { value: TaskPriority, label: string }[]

// Autonomy decides who answers tool requests; no value stops between stages.
// 'full' is left out because the server treats it exactly like 'spec_gated' (IsAllowAll in
// server/internal/taskcontrol/autonomy.go); shownAutonomy maps a stored one.
export const TASK_AUTONOMY_OPTIONS = [
  { value: 'manual', label: 'Manual — you allow tools one by one' },
  { value: 'spec_gated', label: 'Automatic — every built-in tool is allowed' },
] as const satisfies readonly { value: TaskAutonomy, label: string }[]

/** The option a stored value shows as. Mirrors IsAllowAll: a row without a value asks for each tool. */
export function shownAutonomy(stored: string | undefined): (typeof TASK_AUTONOMY_OPTIONS)[number]['value'] {
  return stored === 'spec_gated' || stored === 'full' ? 'spec_gated' : 'manual'
}
