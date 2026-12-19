import type { Agent } from '../../types'
import type { FleetItem } from '../agentGroup'
import { describe, expect, it } from 'vitest'
import { agentGroupOptions, FLEET_FILTERS, fleetCounts, fleetMatches, groupAgents, isNeedsYou, resolveGroup, sortAgents } from '../agentGroup'
import { STALLED_THRESHOLD_SECONDS } from '../format'

function makeAgent(overrides: Partial<Agent> = {}): Agent {
  return {
    pid: 1,
    sessionId: 'sess-1',
    provider: 'claude',
    projectName: 'test-project',
    projectPath: '/test',
    status: 'active',
    uptime: 0,
    lastActivity: new Date(Date.now() - 10_000).toISOString(),
    model: 'claude-opus-4',
    costEstimate: 0,
    currentAction: null,
    errorState: null,
    costUnknown: false,
    pendingPermissions: [],
    channelAvailable: false,
    pipelineTaskId: null,
    machine: null,
    tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
    tasks: [],
    subagents: [],
    meta: null,
    ...overrides,
  } as unknown as Agent
}

function makeItem(overrides: Partial<FleetItem> = {}): FleetItem {
  return {
    kind: 'mac',
    needsYou: false,
    status: 'idle',
    projectKey: 'p-1',
    projectLabel: 'Project',
    model: 'Sonnet',
    spawnerId: '',
    spawnerName: '',
    spawnerDerived: false,
    idleSecs: 10,
    uptime: 0,
    cost: 0,
    ...overrides,
  }
}

describe('sortAgents', () => {
  it('returns a new array and does not mutate the input', () => {
    const list = [makeItem({ uptime: 10 }), makeItem({ uptime: 20 })]
    const result = sortAgents(list, 'longest')
    expect(result).not.toBe(list)
    expect(list.map(i => i.uptime)).toEqual([10, 20])
  })

  it('latest: most recently active first, unknown activity last', () => {
    const result = sortAgents([makeItem({ idleSecs: null, uptime: 3 }), makeItem({ idleSecs: 60, uptime: 2 }), makeItem({ idleSecs: 5, uptime: 1 })], 'latest')
    expect(result.map(i => i.uptime)).toEqual([1, 2, 3])
  })

  it('longest: descending by uptime', () => {
    expect(sortAgents([makeItem({ uptime: 100 }), makeItem({ uptime: 500 })], 'longest').map(i => i.uptime)).toEqual([500, 100])
  })

  it('expensive: descending by cost', () => {
    expect(sortAgents([makeItem({ cost: 0.1 }), makeItem({ cost: 5 })], 'expensive').map(i => i.cost)).toEqual([5, 0.1])
  })
})

describe('groupAgents', () => {
  it('project: keys by project key, so equal labels of different projects stay apart', () => {
    const groups = groupAgents([
      makeItem({ projectKey: 'p-1', projectLabel: 'Website' }),
      makeItem({ projectKey: 'p-2', projectLabel: 'Website' }),
      makeItem({ projectKey: 'p-1', projectLabel: 'Website' }),
    ], 'project')
    expect(groups.map(g => [g.key, g.items.length])).toEqual([['p-1', 2], ['p-2', 1]])
  })

  it('none: one group with a null label', () => {
    const list = [makeItem(), makeItem()]
    const groups = groupAgents(list, 'none')
    expect(groups).toHaveLength(1)
    expect(groups[0].label).toBeNull()
    expect(groups[0].items).toEqual(list)
  })

  it('status: Needs you, Working, Failed, Idle bands; empty bands drop', () => {
    const groups = groupAgents([makeItem({ status: 'idle' }), makeItem({ status: 'waiting' }), makeItem({ status: 'idle' })], 'status')
    expect(groups.map(g => [g.label, g.items.length])).toEqual([['Needs you', 1], ['Idle', 2]])
  })

  it('model: groups by model in first-seen order', () => {
    const groups = groupAgents([makeItem({ model: 'Opus' }), makeItem({ model: 'Sonnet' }), makeItem({ model: 'Opus' })], 'model')
    expect(groups.map(g => [g.label, g.items.length])).toEqual([['Opus', 2], ['Sonnet', 1]])
  })

  it('spawner: buckets by attributed spawner, names it, and trails the unassigned group', () => {
    const groups = groupAgents([
      makeItem({ spawnerId: '' }),
      makeItem({ spawnerId: 'sp-1', spawnerName: 'Claude Code' }),
      makeItem({ spawnerId: 'sp-2' }),
    ], 'spawner')
    expect(groups.map(g => g.label)).toEqual(['Claude Code', 'sp-2', 'Unassigned'])
  })

  it('spawner: marks a group the server derived rather than recorded', () => {
    const groups = groupAgents([makeItem({ spawnerId: 'sp-1', spawnerDerived: true }), makeItem({ spawnerId: 'sp-2' })], 'spawner')
    expect(groups.find(g => g.key === 'sp-1')?.derivedFrom).toMatch(/config directory/)
    expect(groups.find(g => g.key === 'sp-2')?.derivedFrom).toBeUndefined()
  })
})

describe('agentGroupOptions / resolveGroup', () => {
  it('offers spawner grouping only while no spawner is filtered', () => {
    expect(agentGroupOptions('all').map(o => o.value)).toContain('spawner')
    expect(agentGroupOptions('sp-1').map(o => o.value)).not.toContain('spawner')
  })

  it('falls back to "none" when spawner grouping is filtered away', () => {
    expect(resolveGroup('spawner', 'sp-1')).toBe('none')
    expect(resolveGroup('project', 'sp-1')).toBe('project')
  })
})

describe('fleet filters', () => {
  const question = {
    header: 'Choose',
    question: 'Which one?',
    multiSelect: false,
    options: [{ index: 1, label: 'A' }],
    typeSomethingIndex: 2,
    chatAboutIndex: 3,
  }

  it('chips carry the spec labels in order', () => {
    expect(FLEET_FILTERS.map(f => [f.value, f.label])).toEqual([
      ['all', 'All'],
      ['needsYou', 'Needs you'],
      ['mac', 'This Mac'],
      ['remote', 'Remote control'],
      ['cloud', 'Cloud'],
    ])
  })

  it('a pending question, an error and a stalled agent need you; working, your turn and finished do not', () => {
    expect(isNeedsYou(makeAgent({ working: true, pendingQuestion: question as Agent['pendingQuestion'] }), 10)).toBe(true)
    expect(isNeedsYou(makeAgent({ working: true, errorState: 'auth_failed' as Agent['errorState'] }), 10)).toBe(true)
    expect(isNeedsYou(makeAgent({ working: true }), STALLED_THRESHOLD_SECONDS + 1)).toBe(true)
    expect(isNeedsYou(makeAgent({ working: true }), 10)).toBe(false)
    expect(isNeedsYou(makeAgent({ working: false }), 10)).toBe(false)
    expect(isNeedsYou(makeAgent({ status: 'finished', working: false }), 10)).toBe(false)
  })

  const items = [
    makeItem({ kind: 'mac', needsYou: true }),
    makeItem({ kind: 'mac' }),
    makeItem({ kind: 'machine' }),
    makeItem({ kind: 'remote', needsYou: true }),
    makeItem({ kind: 'cloud' }),
    makeItem({ kind: 'cloud' }),
  ]

  it('counts every chip; a machine agent shows under All only', () => {
    expect(fleetCounts(items)).toEqual({ all: 6, needsYou: 2, mac: 2, remote: 1, cloud: 2 })
  })

  it('fleetMatches agrees with the counts for every chip', () => {
    const counts = fleetCounts(items)
    for (const f of FLEET_FILTERS)
      expect(items.filter(i => fleetMatches(f.value, i))).toHaveLength(counts[f.value])
  })
})
