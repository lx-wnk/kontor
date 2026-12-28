import type { OutputMessage } from '@/types'

type Activity = 'read' | 'edited' | 'ran' | 'searched' | 'subagent' | 'task' | 'other'

export interface ToolCall {
  activity: Activity
  name: string
  detail: string
  elided: number
  filePath?: string
  taskStatus?: OutputMessage['taskStatus']
  result?: string
}

export interface ToolGroup {
  kind: 'tool_group'
  calls: ToolCall[]
  start?: string
  end?: string
}

export type ChatEntry = { kind: 'message', msg: OutputMessage } | ToolGroup

const ACTIVITY_OF_TOOL: Record<string, Activity> = {
  Read: 'read',
  NotebookRead: 'read',
  Edit: 'edited',
  MultiEdit: 'edited',
  Write: 'edited',
  NotebookEdit: 'edited',
  Bash: 'ran',
  Grep: 'searched',
  Glob: 'searched',
  LS: 'searched',
  WebSearch: 'searched',
  ToolSearch: 'searched',
}

function toCall(msg: OutputMessage): ToolCall {
  if (msg.role === 'subagent')
    return { activity: 'subagent', name: msg.subagentType && msg.subagentType !== 'general' ? `Subagent ${msg.subagentType}` : 'Subagent', detail: msg.content, elided: 0 }
  if (msg.role === 'task')
    return { activity: 'task', name: 'Task', detail: msg.content, elided: 0, taskStatus: msg.taskStatus }
  const name = msg.toolName || msg.content
  return {
    activity: ACTIVITY_OF_TOOL[name] ?? 'other',
    name: name.startsWith('mcp__') ? name.slice(5).replace('__', ' ') : name,
    detail: msg.detail || msg.filePath || '',
    elided: msg.elided ?? 0,
    filePath: msg.filePath,
  }
}

/** The transcript as it is shown: everything an agent does between two messages is one group. */
export function groupMessages(messages: readonly OutputMessage[]): ChatEntry[] {
  const entries: ChatEntry[] = []
  const callById = new Map<string, ToolCall>()
  let group: ToolGroup | null = null

  for (const msg of messages) {
    if (msg.role === 'tool_call' || msg.role === 'subagent' || msg.role === 'task') {
      if (!group) {
        group = { kind: 'tool_group', calls: [], start: msg.timestamp }
        entries.push(group)
      }
      const call = toCall(msg)
      group.calls.push(call)
      group.end = msg.timestamp ?? group.end
      if (msg.toolUseId)
        callById.set(msg.toolUseId, call)
    }
    else if (msg.role === 'tool_result') {
      const call = msg.toolUseId ? callById.get(msg.toolUseId) : group?.calls.at(-1)
      if (call)
        call.result = msg.content
      if (group)
        group.end = msg.timestamp ?? group.end
    }
    else {
      group = null
      entries.push({ kind: 'message', msg })
    }
  }
  return entries
}

export const countOf = (n: number, noun: string) => `${n} ${noun}${n === 1 ? '' : 's'}`

const distinct = (calls: ToolCall[], key: (c: ToolCall) => string) => new Set(calls.map(key)).size

const SENTENCE: Record<Activity, (calls: ToolCall[]) => string> = {
  read: calls => `read ${countOf(distinct(calls, c => c.detail), 'file')}`,
  edited: calls => `edited ${countOf(distinct(calls, c => c.detail), 'file')}`,
  ran: calls => `ran ${countOf(calls.length, 'command')}`,
  searched: calls => calls.length === 1 ? 'searched once' : `searched ${calls.length} times`,
  subagent: calls => `started ${countOf(calls.length, 'subagent')}`,
  task: calls => `updated ${countOf(distinct(calls, c => c.detail), 'task')}`,
  other: calls => distinct(calls, c => c.name) === 1 ? `used ${calls[0].name}` : `used ${countOf(distinct(calls, c => c.name), 'tool')}`,
}

/** What a group did, in the order it began: "Read 6 files, ran 2 commands". */
export function summarizeCalls(calls: readonly ToolCall[]): string {
  const byActivity = new Map<Activity, ToolCall[]>()
  for (const call of calls)
    byActivity.set(call.activity, [...(byActivity.get(call.activity) ?? []), call])
  const text = [...byActivity].map(([activity, list]) => SENTENCE[activity](list)).join(', ')
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/** The files the session's own edit tools wrote, in the order of their first edit; what a command changed is not known here. */
export function changedFiles(entries: readonly ChatEntry[]): string[] {
  const calls = entries.flatMap(e => e.kind === 'tool_group' ? e.calls : [])
  return [...new Set(calls.flatMap(c => c.activity === 'edited' && c.filePath ? [c.filePath] : []))]
}

export function tasksLabel(tasks: readonly { status: string }[]): string {
  return `Tasks, ${tasks.filter(t => t.status === 'completed').length} of ${tasks.length} done`
}
