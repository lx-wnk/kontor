import type { NeedsYouState } from '@/composables/openTask'
import type { GitHubRepoSummary } from '@/features/cockpit'
import type { NoteRef } from '@/features/knowhow'
import type { NextKind, NextThing } from '@/features/mission'
import type { Agent } from '@/types'
import { NEEDS_YOU_UNKNOWN } from '@/composables/openTask'
import { KIND_RANK } from '@/features/mission'
import { attentionFor } from '@/utils/attention'
import { agentDisplayStatus, statusLabel } from '@/utils/statusColors'

const HEADLINE_NONE: Record<NeedsYouState, string> = {
  ready: 'Nothing needs you',
  loading: 'Checking what needs you',
  failed: 'Could not check what needs you',
}

export function heroHeadline(n: number, state: NeedsYouState): string {
  return n === 0 ? HEADLINE_NONE[state] : `${n} ${n === 1 ? 'needs' : 'need'} you`
}

const KIND_NOUN: Record<NextKind, [string, string]> = {
  permission: ['permission', 'permissions'],
  blocked: ['blocked agent', 'blocked agents'],
  question: ['question', 'questions'],
  dialog: ['terminal dialog', 'terminal dialogs'],
  capability: ['capability request', 'capability requests'],
  mail: ['mail', 'mails'],
  task_waiting: ['task', 'tasks'],
  plan: ['plan to review', 'plans to review'],
  task_failed: ['failed task', 'failed tasks'],
  failed: ['failed run', 'failed runs'],
  finished: ['finished agent', 'finished agents'],
}

function sentence(parts: string[]): string {
  return parts.length < 2 ? parts.join('') : `${parts.slice(0, -1).join(', ')} and ${parts.at(-1)}`
}

export function heroSummary(things: readonly NextThing[], working: number, state: NeedsYouState): string {
  if (state === 'loading' && !things.length)
    return 'Loading your agents and tasks.'
  const counts = new Map<NextKind, number>()
  for (const t of things)
    counts.set(t.kind, (counts.get(t.kind) ?? 0) + 1)
  const parts = [...counts].sort(([a], [b]) => KIND_RANK[a] - KIND_RANK[b]).map(([k, n]) => `${n} ${KIND_NOUN[k][n === 1 ? 0 : 1]}`)
  const waiting = parts.length ? `${sentence(parts)} ${things.length === 1 ? 'waits' : 'wait'}.` : 'Nothing is waiting.'
  const busy = working === 0 ? 'No agent is working.' : `${working} ${working === 1 ? 'agent is' : 'agents are'} working.`
  if (state === 'failed')
    return [parts.length ? waiting : '', NEEDS_YOU_UNKNOWN.failed, busy].filter(Boolean).join(' ')
  return `${waiting} ${busy}`
}

/** A pull request without involvement comes from a server that only lists the user's own. */
export function githubCounts(repos: readonly GitHubRepoSummary[]): { failing: number, reviews: number } {
  let failing = 0
  let reviews = 0
  for (const pr of repos.flatMap(r => r.pullRequests)) {
    const inv = pr.involvement
    if (inv?.includes('review_requested'))
      reviews++
    else if (pr.checks?.state === 'failure' && (!inv || inv.includes('author')))
      failing++
  }
  return { failing, reviews }
}

export function recentWrites(refs: readonly NoteRef[], limit: number): NoteRef[] {
  const seen = new Set<string>()
  return refs.filter(r => r.kind === 'wrote').sort((a, b) => b.atMs - a.atMs).filter(r => !seen.has(r.path) && !!seen.add(r.path)).slice(0, limit)
}

export function liveAgents(agents: readonly Agent[], limit: number): Agent[] {
  return agents.filter(a => a.status !== 'finished').sort((a, b) => Date.parse(b.lastActivity) - Date.parse(a.lastActivity)).slice(0, limit)
}

export type LiveTone = 'working' | 'waiting' | 'idle' | 'error'

export function liveStatus(agent: Agent): { tone: LiveTone, label: string } {
  if (agent.errorState)
    return { tone: 'error', label: 'Error' }
  const attention = attentionFor(agent, null)
  if (attention && attention.kind !== 'yourTurn')
    return { tone: 'waiting', label: agent.waitingFor ? statusLabel(agentDisplayStatus(agent)) : 'Waiting' }
  switch (agentDisplayStatus(agent)) {
    case 'working': return { tone: 'working', label: 'Working' }
    // Without a prompt this is a turn that ended minutes ago.
    case 'waiting':
    case 'replied': return { tone: 'idle', label: 'Your turn' }
    default: return { tone: 'idle', label: 'Idle' }
  }
}

export function agentLabel(agent: Pick<Agent, 'projectName' | 'sessionTitle' | 'pipelineTaskTitle'>): string {
  const title = agent.sessionTitle || agent.pipelineTaskTitle
  return title ? `${agent.projectName} · ${title}` : agent.projectName
}
