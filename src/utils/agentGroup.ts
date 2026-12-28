import type { Agent } from '../types'
import { attentionFor } from './attention'

export const FLEET_FILTERS = [
  { value: 'all', label: 'All' },
  // Not "Needs you": that name belongs to the list, which also holds pipeline tasks.
  { value: 'needsYou', label: 'Waiting' },
  { value: 'mac', label: 'This Mac' },
  { value: 'remote', label: 'Remote control' },
  { value: 'cloud', label: 'Cloud' },
] as const

export type FleetFilter = typeof FLEET_FILTERS[number]['value']

// 'machine' is an agent another Kontor machine reported; it has no chip of its own and shows under All.
export type FleetKind = 'mac' | 'machine' | 'remote' | 'cloud'
export type FleetStatus = 'working' | 'waiting' | 'idle' | 'error'

/** The fields the partition, sort and grouping read; the Fleet's row model extends it. */
export interface FleetItem {
  kind: FleetKind
  needsYou: boolean
  status: FleetStatus
  projectKey: string
  projectLabel: string
  model: string
  spawnerId: string
  spawnerName: string
  spawnerDerived: boolean
  /** Seconds since the last activity; null when unknown. */
  idleSecs: number | null
  uptime: number
  /** Null where Kontor has no cost (cloud rows). */
  cost: number | null
}

/** A local agent that waits on a person; "your turn" alone does not count. */
export function isNeedsYou(agent: Agent, secs: number | null): boolean {
  const attention = attentionFor(agent, secs)
  return attention !== null && attention.kind !== 'yourTurn'
}

export function fleetMatches(filter: FleetFilter, item: Pick<FleetItem, 'kind' | 'needsYou'>): boolean {
  if (filter === 'all')
    return true
  return filter === 'needsYou' ? item.needsYou : item.kind === filter
}

export function fleetCounts(items: Array<Pick<FleetItem, 'kind' | 'needsYou'>>): Record<FleetFilter, number> {
  const counts = { all: items.length, needsYou: 0, mac: 0, remote: 0, cloud: 0 }
  for (const item of items) {
    if (item.needsYou)
      counts.needsYou += 1
    if (item.kind in counts)
      counts[item.kind as 'mac' | 'remote' | 'cloud'] += 1
  }
  return counts
}

export const AGENT_SORT_OPTIONS = [
  { value: 'latest', label: 'Latest active' },
  { value: 'longest', label: 'Longest running' },
  { value: 'expensive', label: 'Most expensive' },
] as const

// The control that renders these is already labelled "Group", so the options
// name the dimension alone instead of repeating "Group by …" in every row.
export const AGENT_GROUP_OPTIONS = [
  { value: 'none', label: 'No grouping' },
  { value: 'project', label: 'Project' },
  { value: 'status', label: 'Status' },
  { value: 'model', label: 'Model' },
  { value: 'spawner', label: 'Spawner' },
] as const

export type AgentSort = typeof AGENT_SORT_OPTIONS[number]['value']
export type AgentGroup = typeof AGENT_GROUP_OPTIONS[number]['value']

const UNASSIGNED_SPAWNER_KEY = '__unassigned__'
export const NO_PROJECT_KEY = '__none__'

/** Grouping by spawner is redundant while a single spawner is filtered, so the option drops out. */
export function agentGroupOptions(spawnerFilter: string): ReadonlyArray<{ value: AgentGroup, label: string }> {
  return spawnerFilter === 'all'
    ? AGENT_GROUP_OPTIONS
    : AGENT_GROUP_OPTIONS.filter(o => o.value !== 'spawner')
}

/** Falls back to 'none' when the stored grouping is unavailable under the current filter. */
export function resolveGroup(groupBy: AgentGroup, spawnerFilter: string): AgentGroup {
  return agentGroupOptions(spawnerFilter).some(o => o.value === groupBy) ? groupBy : 'none'
}

export interface AgentGrouping<T extends FleetItem = FleetItem> {
  key: string
  label: string | null
  items: T[]
  /** Set when the grouping was derived rather than recorded; carries the why. */
  derivedFrom?: string
}

const STATUS_BANDS: Array<{ key: FleetStatus, label: string }> = [
  { key: 'waiting', label: 'Needs you' },
  { key: 'working', label: 'Working' },
  { key: 'error', label: 'Failed' },
  { key: 'idle', label: 'Idle' },
]

export function sortAgents<T extends FleetItem>(list: T[], sortBy: AgentSort): T[] {
  const sorted = [...list]
  if (sortBy === 'longest')
    sorted.sort((a, b) => b.uptime - a.uptime)
  else if (sortBy === 'expensive')
    sorted.sort((a, b) => (b.cost ?? 0) - (a.cost ?? 0))
  // latest: ascending seconds-since-activity = most-recently-active first
  else
    sorted.sort((a, b) => (a.idleSecs ?? Infinity) - (b.idleSecs ?? Infinity))
  return sorted
}

function bucketBy<T extends FleetItem>(list: T[], keyOf: (item: T) => { key: string, label: string }): Array<AgentGrouping<T>> {
  const seen = new Map<string, AgentGrouping<T>>()
  for (const item of list) {
    const { key, label } = keyOf(item)
    const bucket = seen.get(key)
    if (bucket)
      bucket.items.push(item)
    else
      seen.set(key, { key, label, items: [item] })
  }
  return Array.from(seen.values())
}

// Project names are free text and need not be unique, so the Kontor project ID
// is the identity; an agent outside every project falls back to its folder name.
export function agentProjectKey(agent: Agent): string {
  return agent.projectId || agent.projectName
}

export function groupAgents<T extends FleetItem>(list: T[], groupBy: AgentGroup): Array<AgentGrouping<T>> {
  // Sessions without a project trail the named groups, as unassigned spawners do.
  if (groupBy === 'project') {
    return bucketBy(list, item => ({ key: item.projectKey, label: item.projectLabel }))
      .sort((a, b) => Number(a.key === NO_PROJECT_KEY) - Number(b.key === NO_PROJECT_KEY))
  }

  if (groupBy === 'status') {
    return STATUS_BANDS
      .map(band => ({ key: band.key, label: band.label, items: list.filter(i => i.status === band.key) }))
      .filter(g => g.items.length > 0)
  }

  if (groupBy === 'model')
    return bucketBy(list, item => ({ key: item.model, label: item.model }))

  if (groupBy === 'spawner') {
    // The server attributes each agent to a configured spawner (from its
    // pipeline task, or from the config dir its process runs on); anything it
    // could not place lands in one trailing bucket.
    const groups = bucketBy(list, item => (
      item.spawnerId
        ? { key: item.spawnerId, label: item.spawnerName || item.spawnerId }
        : { key: UNASSIGNED_SPAWNER_KEY, label: 'Unassigned' }
    ))
    for (const group of groups) {
      if (group.items.some(i => i.spawnerDerived))
        group.derivedFrom = 'Derived from the config directory these sessions run on'
    }
    // Unattributed agents are the residual bucket, so they trail the named ones.
    return groups.sort((a, b) =>
      Number(a.key === UNASSIGNED_SPAWNER_KEY) - Number(b.key === UNASSIGNED_SPAWNER_KEY))
  }

  return [{ key: 'all', label: null, items: list }]
}
