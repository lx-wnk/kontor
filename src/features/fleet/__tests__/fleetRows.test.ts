import type { CloudAccount, CloudSessionView, RemoteCloudAccount, RemoteCloudSession } from '@/features/cloud/composables/useCloudSessions'
import type { Agent } from '@/types'
import { describe, expect, it } from 'vitest'
import { accountLabel, agentRow, cloudRows } from '../fleetRows'

function makeAgent(overrides: Partial<Agent> = {}): Agent {
  return {
    pid: 1,
    sessionId: 'sess-1',
    provider: 'claude',
    projectName: 'kontor',
    projectPath: '/repo/kontor',
    cwd: '/repo/kontor',
    status: 'active',
    working: false,
    uptime: 60,
    lastActivity: new Date().toISOString(),
    lastTools: [],
    costEstimate: 1.5,
    tokenUsage: { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheCreationTokens: 0 },
    tasks: [],
    subagents: [],
    ...overrides,
  } as unknown as Agent
}

function makeSession(id: string, overrides: Partial<CloudSessionView> = {}): CloudSessionView {
  return {
    id,
    sessionId: `session_${id}`,
    url: `https://claude.ai/code/session_${id}`,
    spawnerId: 'sp1',
    title: `Title ${id}`,
    origin: 'started',
    lastMessage: '',
    lastMessageAt: null,
    lastError: '',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function makeRemote(id: string, overrides: Partial<RemoteCloudSession> = {}): RemoteCloudSession {
  return {
    id,
    url: `https://claude.ai/code/${id}`,
    title: `Remote ${id}`,
    status: 'idle',
    environmentKind: 'anthropic_cloud',
    connectionStatus: '',
    lifecycleStatus: 'active',
    workerStatus: '',
    origin: '',
    repository: 'lx-wnk/kontor',
    branch: 'main',
    model: 'claude-sonnet-4',
    lastEventAt: '2026-01-02T00:00:00Z',
    updatedAt: '2026-01-02T00:00:00Z',
    createdAt: '2026-01-01T00:00:00Z',
    unread: false,
    pinned: false,
    ...overrides,
  }
}

const account: CloudAccount = {
  configDir: '/home/me/.claude-work',
  spawners: [{ id: 'sp1', name: 'Claude Code · work' }],
  auth: null,
  ready: true,
  loginHint: '',
}
const remoteAccount = (sessions: RemoteCloudSession[]): RemoteCloudAccount => ({ configDir: account.configDir, sessions, more: false })

describe('agentRow', () => {
  it('says what a session waits for instead of its last action, and only offers to open what is answered in the terminal', () => {
    const waits = (over: Partial<Agent>) => agentRow(makeAgent({ status: 'waiting', statusReported: true, currentAction: 'Bash: make', ...over }), 400)
    expect(waits({ waitingFor: 'permission', awaitingTerminalPermission: true }))
      .toMatchObject({ status: 'waiting', needsYou: true, doing: 'Waits for a permission', action: { kind: 'open', label: 'Review request' } })
    expect(waits({ waitingFor: 'question' }))
      .toMatchObject({ status: 'waiting', needsYou: true, doing: 'Waits for an answer', action: { kind: 'open', label: 'Open' } })
    expect(waits({ waitingFor: 'terminal', awaitingTerminalDialog: true }))
      .toMatchObject({ status: 'waiting', needsYou: true, doing: 'Waits in the terminal', action: { kind: 'open', label: 'Open' } })
  })

  it('stays Working while a reported tool call runs for minutes', () => {
    const pendingToolUse = { id: 't', tool: 'Bash', pattern: 'make', patternDisplay: 'make' }
    expect(agentRow(makeAgent({ working: true, statusReported: true, pendingToolUse }), 1200)).toMatchObject({ status: 'working', needsYou: false })
  })

  it('a working agent is a This Mac row with its cost and current action', () => {
    const row = agentRow(makeAgent({ working: true, currentAction: 'Edit handler.go', sessionTitle: 'feat/x' }), 5)
    expect(row).toMatchObject({ key: 'sess-1', kind: 'mac', status: 'working', needsYou: false, place: 'This Mac', title: 'feat/x', doing: 'Edit handler.go', cost: 1.5, action: null })
    expect(row.project).toBe('Kontor')
  })

  it('an agent from another machine carries that machine as its place and stays out of the This Mac chip', () => {
    const row = agentRow(makeAgent({ machine: 'studio' }), 5)
    expect(row).toMatchObject({ kind: 'machine', place: 'studio' })
  })

  it('a non-Claude agent is labelled with its spawner', () => {
    expect(agentRow(makeAgent({ provider: 'codex', spawnerName: 'Codex · work' }), 5).spawnerName).toBe('Codex · work')
    expect(agentRow(makeAgent({ provider: 'codex' }), 5).spawnerName).toBe('codex')
    expect(agentRow(makeAgent(), 5).spawnerName).toBe('')
  })

  it('a permission request that the pipeline can resolve offers Allow and Deny', () => {
    const row = agentRow(makeAgent({ working: true, pipelineTaskId: 't1', pendingPermissions: [{ id: 'p1' }] as Agent['pendingPermissions'] }), 5)
    expect(row).toMatchObject({ status: 'waiting', needsYou: true, action: { kind: 'permission' } })
  })

  it('a question offers an Answer action that opens the detail', () => {
    const row = agentRow(makeAgent({ working: true, pendingQuestion: { question: 'Q?' } as Agent['pendingQuestion'] }), 5)
    expect(row).toMatchObject({ status: 'waiting', needsYou: true, action: { kind: 'open', label: 'Answer' } })
  })

  it('a failed run is an error row that still needs you', () => {
    const row = agentRow(makeAgent({ working: true, errorState: 'auth_failed' as Agent['errorState'] }), 5)
    expect(row).toMatchObject({ status: 'error', needsYou: true })
  })

  it('a finished agent is idle with no action', () => {
    expect(agentRow(makeAgent({ status: 'finished' }), 5)).toMatchObject({ status: 'idle', needsYou: false, action: null })
  })

  it('an agent without a known cost has a null cost', () => {
    expect(agentRow(makeAgent({ costUnknown: true }), 5)).toMatchObject({ cost: null, costUnknown: true })
  })

  it('the Kontor session is no project named after its cache folder', () => {
    expect(agentRow(makeAgent({ projectName: 'session', managedBy: 'kontor' }), 5)).toMatchObject({ project: 'Kontor session', projectKey: 'kontor' })
  })

  it('searchText gathers path, last output, session id, action and machine', () => {
    const { searchText } = agentRow(makeAgent({ projectPath: '/srv/Zebra', lastOutput: 'Built It', machine: 'box' } as Partial<Agent>), 5)
    for (const part of ['/srv/zebra', 'built it', 'box', makeAgent().sessionId.toLowerCase()])
      expect(searchText).toContain(part)
  })
})

describe('cloudRows', () => {
  it('a tracked session is a Cloud row labelled with its account, no cost', () => {
    const [row] = cloudRows([makeSession('a')], [account], [remoteAccount([])])
    expect(row).toMatchObject({ key: 'session_a', kind: 'cloud', status: 'idle', title: 'Title a', place: 'Cloud', spawnerName: 'Claude Code · work', cost: null, url: 'https://claude.ai/code/session_a', needsYou: false })
    expect(row.cloud?.id).toBe('a')
  })

  it('a tracked session without a matching account says so instead of calling it default', () => {
    const [row] = cloudRows([makeSession('a')], [], [])
    expect(row!.spawnerName).toBe('Unknown account')
  })

  it('a tracked session takes its status and repository from the matching claude.ai session', () => {
    const [row] = cloudRows([makeSession('a')], [account], [remoteAccount([makeRemote('session_a', { status: 'running' })])])
    expect(row).toMatchObject({ status: 'working', project: 'Kontor' })
  })

  it('a tracked Remote Control session stays a Remote control row, offline when disconnected', () => {
    const rc = makeRemote('session_a', { environmentKind: 'bridge', repository: '' })
    const [row] = cloudRows([makeSession('a')], [account], [remoteAccount([rc])])
    expect(row).toMatchObject({ key: 'session_a', kind: 'remote', place: 'Remote control', offline: false, project: 'No project', projectLabel: 'No project' })
    const [offline] = cloudRows([makeSession('a')], [account], [remoteAccount([{ ...rc, connectionStatus: 'disconnected' }])])
    expect(offline).toMatchObject({ kind: 'remote', place: 'Remote control', offline: true })
  })

  it('a tracked session with an error shows as failed', () => {
    const [row] = cloudRows([makeSession('a', { lastError: 'boom' })], [account], [])
    expect(row).toMatchObject({ status: 'error', doing: 'boom' })
  })

  it('remote sessions Kontor already tracks are listed once', () => {
    const rows = cloudRows([makeSession('a')], [account], [remoteAccount([makeRemote('session_a'), makeRemote('other')])])
    expect(rows.map(r => r.key)).toEqual(['session_a', 'other'])
  })

  it('a Remote Control session is a Remote control row, offline when disconnected', () => {
    const [row] = cloudRows([], [account], [remoteAccount([makeRemote('rc', { environmentKind: 'bridge', connectionStatus: 'disconnected' })])])
    expect(row).toMatchObject({ kind: 'remote', place: 'Remote control', offline: true, cost: null })
  })

  it('a session of an unknown environment or origin, a Cowork one say, is still a Cloud row', () => {
    const rows = cloudRows([], [account], [remoteAccount([makeRemote('cw', { environmentKind: 'cowork', origin: 'claude_desktop' }), makeRemote('bare', { environmentKind: '' })])])
    expect(rows.map(r => [r.key, r.kind])).toEqual([['cw', 'cloud'], ['bare', 'cloud']])
  })

  it('a running claude.ai session is working and an archived one says so', () => {
    const rows = cloudRows([], [account], [remoteAccount([makeRemote('r1', { workerStatus: 'running' }), makeRemote('r2', { lifecycleStatus: 'archived' })])])
    expect(rows.map(r => [r.status, r.doing])).toEqual([['working', 'lx-wnk/kontor · main'], ['idle', 'Archived']])
  })

  it('groups with the Kontor project the server names, else with a local agent in a folder of that name', () => {
    const rows = cloudRows([], [account], [remoteAccount([
      makeRemote('a', { environmentKind: 'bridge', repository: '', projectId: 'p1', projectName: 'My app' }),
      makeRemote('b', { environmentKind: 'bridge', repository: '', projectName: 'side-tool' }),
      makeRemote('c'),
    ])])
    expect(rows.map(r => [r.projectKey, r.project])).toEqual([['p1', 'My app'], ['side-tool', 'Side Tool'], [agentRow(makeAgent(), 5).projectKey, 'Kontor']])
  })

  it('a remote session carries the account spawner for tracking', () => {
    const [row] = cloudRows([], [account], [remoteAccount([makeRemote('r1')])])
    expect(row).toMatchObject({ spawnerId: 'sp1', spawnerName: 'Claude Code · work', remote: { id: 'r1' } })
  })
})

describe('accountLabel', () => {
  it('reads the default account, a dir under home as ~/…, and any other dir by its last segment', () => {
    expect(accountLabel('', '/home/me')).toBe('Default account')
    expect(accountLabel('/home/me/.claude-work', '/home/me')).toBe('~/.claude-work')
    expect(accountLabel('/home/meg/.claude', '/home/me')).toBe('.claude')
    expect(accountLabel('/home/me/.claude-work', '')).toBe('.claude-work')
  })
})
