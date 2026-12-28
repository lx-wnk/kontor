import type { CloudAccount, CloudSessionView, RemoteCloudAccount, RemoteCloudSession } from '@/features/cloud'
import type { Agent } from '@/types'
import type { FleetItem } from '@/utils/agentGroup'
import { ManagedByKontor } from '@/sdk.generated'
import { SPAWNER_SOURCE_ENV } from '@/types'
import { agentProjectKey, isNeedsYou, NO_PROJECT_KEY } from '@/utils/agentGroup'
import { answerableQuestion, attentionFor } from '@/utils/attention'
import { homeRelative, secondsSince, shortModel } from '@/utils/format'
import { friendlyProjectName } from '@/utils/friendlyProjectName'
import { agentDisplayStatus, statusLabel } from '@/utils/statusColors'

export interface FleetAction {
  /** 'permission' resolves in the row (Allow/Deny); 'open' selects the row for its detail. */
  kind: 'permission' | 'open'
  label: string
}

export interface FleetRow extends FleetItem {
  /** The session id; what `fleetFocusKey` carries. */
  key: string
  project: string
  title: string
  /** Where it runs: "This Mac", another machine, "Remote control" or "Cloud". */
  place: string
  /** A Remote Control session whose computer is not connected. */
  offline: boolean
  doing: string
  action: FleetAction | null
  /** True for a local agent whose provider reports no cost; the UI shows `?`. */
  costUnknown: boolean
  /** Lower-cased text the search box matches against. */
  searchText: string
  url?: string
  agent?: Agent
  cloud?: CloudSessionView
  remote?: RemoteCloudSession
}

export const FLEET_STATUS_LABEL: Record<FleetRow['status'], string> = { working: 'Working', waiting: 'Needs you', idle: 'Idle', error: 'Failed' }

/** What a row is called: its project has its own place, so it only stands in for a missing title. */
export const rowName = (row: Pick<FleetRow, 'title' | 'project'>) => row.title || row.project

const OPEN_LABEL: Record<string, string> = { question: 'Answer', permission: 'Review request', dialog: 'Open', error: 'Review', stalled: 'Check' }

export function agentRow(agent: Agent, secs: number | null): FleetRow {
  const attention = attentionFor(agent, secs)
  const needsYou = isNeedsYou(agent, secs)
  const resolvable = attention?.kind === 'permission' && Boolean(agent.pipelineTaskId && agent.pendingPermissions?.length)
  let status: FleetRow['status'] = 'idle'
  if (attention?.kind === 'error')
    status = 'error'
  else if (needsYou)
    status = 'waiting'
  else if (agentDisplayStatus(agent) === 'working')
    status = 'working'

  let action: FleetAction | null = null
  if (resolvable)
    action = { kind: 'permission', label: 'Allow' }
  else if (needsYou && attention)
    action = { kind: 'open', label: attention.kind === 'question' && !answerableQuestion(agent) ? 'Open' : OPEN_LABEL[attention.kind] ?? 'Open' }

  // Its folder is Kontor's own cache directory, no project.
  const kontor = agent.managedBy === ManagedByKontor
  const project = kontor ? 'Kontor session' : friendlyProjectName(agent.projectName)

  return {
    key: agent.sessionId,
    kind: agent.machine ? 'machine' : 'mac',
    status,
    needsYou,
    project,
    projectKey: kontor ? ManagedByKontor : agentProjectKey(agent),
    projectLabel: project,
    title: agent.sessionTitle ?? '',
    place: agent.machine || 'This Mac',
    offline: false,
    doing: (agent.waitingFor && statusLabel(agentDisplayStatus(agent))) || agent.currentAction || attention?.label || agent.lastTools.at(-1)?.name || (status === 'idle' ? 'Idle' : ''),
    cost: agent.costUnknown ? null : agent.costEstimate,
    costUnknown: Boolean(agent.costUnknown),
    searchText: [agent.projectName, agent.projectPath, agent.lastOutput, agent.sessionId, agent.currentAction, agent.machine, agent.sessionTitle].filter(Boolean).join(' ').toLowerCase(),
    model: shortModel(agent.model ?? null),
    spawnerId: agent.spawnerId ?? '',
    spawnerName: agent.spawnerName || (agent.provider === 'claude' ? '' : agent.provider),
    spawnerDerived: agent.spawnerSource === SPAWNER_SOURCE_ENV,
    idleSecs: secs,
    uptime: agent.uptime,
    action,
    agent,
  }
}

const accountName = (configDir: string) => configDir.split('/').filter(Boolean).at(-1) ?? 'default'

/** How an account reads in a notice: "Default account", `~/…` under home, else its last path segment. */
export function accountLabel(configDir: string, home: string): string {
  if (!configDir)
    return 'Default account'
  const short = homeRelative(configDir, home)
  return short === configDir ? accountName(configDir) : short
}
const isRunning = (s: RemoteCloudSession) => s.status === 'running' || s.workerStatus === 'running'

// The server names the Kontor project or, on this computer, the folder; else the
// repository's name is the key, as a local agent outside every project has its folder's.
function cloudProject(s: RemoteCloudSession | undefined): Pick<FleetRow, 'project' | 'projectKey' | 'projectLabel'> {
  const name = s?.projectName || s?.repository.split('/').at(-1)
  if (!name)
    return { project: 'No project', projectKey: NO_PROJECT_KEY, projectLabel: 'No project' }
  return { project: friendlyProjectName(name), projectKey: s?.projectId || name, projectLabel: friendlyProjectName(name) }
}

// Tracking a Remote Control session keeps it what it is: a session on a computer, not in the cloud.
function cloudPlace(s: RemoteCloudSession | undefined): Pick<FleetRow, 'kind' | 'place' | 'offline'> {
  return s?.environmentKind === 'bridge'
    ? { kind: 'remote', place: 'Remote control', offline: s.connectionStatus === 'disconnected' }
    : { kind: 'cloud', place: 'Cloud', offline: false }
}

function remoteDoing(s: RemoteCloudSession): string {
  if (s.lifecycleStatus === 'archived')
    return 'Archived'
  return s.repository ? `${s.repository}${s.branch ? ` · ${s.branch}` : ''}` : (isRunning(s) ? 'Running' : 'Idle')
}

/** Tracked cloud sessions first, then every other session claude.ai lists; Remote Control ones are `remote`. */
export function cloudRows(
  sessions: readonly CloudSessionView[],
  accounts: readonly CloudAccount[],
  remoteAccounts: readonly RemoteCloudAccount[],
  nowMs: number = Date.now(),
): FleetRow[] {
  const accountBySpawner = new Map(accounts.flatMap(a => a.spawners.map(s => [s.id, a] as const)))
  const remoteById = new Map(remoteAccounts.flatMap(a => a.sessions.map(s => [s.id, s] as const)))
  const tracked = new Set(sessions.map(s => s.sessionId))
  const base = (iso: string | null | undefined, created: string) => ({
    needsYou: false,
    cost: null,
    costUnknown: false,
    action: null,
    idleSecs: secondsSince(iso ?? null, nowMs),
    uptime: secondsSince(created, nowMs) ?? 0,
  })

  const rows: FleetRow[] = sessions.map((s) => {
    const account = accountBySpawner.get(s.spawnerId)
    const remote = remoteById.get(s.sessionId)
    const repository = remote?.repository ?? ''
    const spawner = account?.spawners.find(sp => sp.id === s.spawnerId)
    return {
      ...base(s.lastMessageAt ?? s.updatedAt, s.createdAt),
      key: s.sessionId,
      ...cloudPlace(remote),
      ...cloudProject(remote),
      status: s.lastError ? 'error' : (remote && isRunning(remote) ? 'working' : 'idle'),
      title: s.title,
      doing: s.lastError || s.lastMessage || (remote ? remoteDoing(remote) : 'Idle'),
      model: shortModel(remote?.model || null),
      spawnerId: s.spawnerId,
      spawnerName: spawner?.name ?? 'Unknown account',
      spawnerDerived: false,
      url: s.url,
      cloud: s,
      remote,
      searchText: [s.title, s.sessionId, s.lastMessage, repository, remote?.branch].filter(Boolean).join(' ').toLowerCase(),
    }
  })

  for (const account of remoteAccounts) {
    const spawner = accounts.find(a => a.configDir === account.configDir)?.spawners[0]
    for (const s of account.sessions) {
      if (tracked.has(s.id))
        continue
      const archived = s.lifecycleStatus === 'archived'
      rows.push({
        ...base(s.lastEventAt || s.updatedAt, s.createdAt),
        key: s.id,
        ...cloudPlace(s),
        ...cloudProject(s),
        status: isRunning(s) && !archived ? 'working' : 'idle',
        title: s.title || 'Untitled session',
        doing: remoteDoing(s),
        model: shortModel(s.model || null),
        spawnerId: spawner?.id ?? '',
        spawnerName: spawner?.name ?? accountName(account.configDir),
        spawnerDerived: false,
        url: s.url,
        remote: s,
        searchText: [s.title, s.id, s.repository, s.branch].filter(Boolean).join(' ').toLowerCase(),
      })
    }
  }
  return rows
}
