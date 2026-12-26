import type { GitHubRepoSummary } from '@/features/cockpit/composables/useGitHubSummary'
import type { NoteRef } from '@/features/knowhow/noteRefs'
import type { NextThing } from '@/features/mission'
import { describe, expect, it } from 'vitest'
import { agentLabel, githubCounts, heroHeadline, heroSummary, liveAgents, liveStatus, recentWrites } from '../zentrale'

const thing = (kind: NextThing['kind']): NextThing => ({ kind, key: kind, since: '', taskId: '', taskTitle: '', projectName: '', stage: '', why: '' })

describe('hero', () => {
  it('leads with how many things need you', () => {
    expect(heroHeadline(0, 'ready')).toBe('Nothing needs you')
    expect(heroHeadline(1, 'ready')).toBe('1 needs you')
    expect(heroHeadline(3, 'ready')).toBe('3 need you')
  })

  it('summarises the kinds that wait and the agents that work', () => {
    expect(heroSummary([], 0, 'ready')).toBe('Nothing is waiting. No agent is working.')
    expect(heroSummary([thing('permission')], 0, 'ready')).toBe('1 permission waits. No agent is working.')
    expect(heroSummary([thing('question'), thing('question')], 0, 'ready')).toBe('2 questions wait. No agent is working.')
    expect(heroSummary([thing('permission'), thing('question'), thing('question')], 1, 'ready'))
      .toBe('1 permission and 2 questions wait. 1 agent is working.')
    expect(heroSummary([thing('plan'), thing('failed'), thing('permission')], 4, 'ready'))
      .toBe('1 permission, 1 plan to review and 1 failed run wait. 4 agents are working.')
  })
})

describe('hero without a complete list', () => {
  it('never says that nothing needs you', () => {
    expect(heroHeadline(0, 'loading')).toBe('Checking what needs you')
    expect(heroHeadline(0, 'failed')).toBe('Could not check what needs you')
    expect(heroHeadline(2, 'failed')).toBe('2 need you')
    expect(heroSummary([], 0, 'loading')).toBe('Loading your agents and tasks.')
    expect(heroSummary([], 1, 'failed')).toBe('Could not load everything that may need you. 1 agent is working.')
    expect(heroSummary([thing('task_failed'), thing('task_waiting')], 0, 'failed'))
      .toBe('1 task and 1 failed task wait. Could not load everything that may need you. No agent is working.')
  })
})

describe('githubCounts', () => {
  const pr = (over: object) => ({ number: 1, title: 't', author: 'a', url: '', draft: false, updatedAt: '', ...over })
  it('counts failing checks on your pull requests and review requests', () => {
    const repos: GitHubRepoSummary[] = [{
      repo: 'o/r',
      pullRequests: [
        pr({ involvement: ['author'], checks: { state: 'failure', passed: 0, failed: 2, total: 2, url: '' } }),
        pr({ involvement: ['review_requested'], checks: { state: 'failure', passed: 0, failed: 1, total: 1, url: '' } }),
        pr({ involvement: ['author'], checks: { state: 'success', passed: 1, failed: 0, total: 1, url: '' } }),
        pr({ involvement: ['review_requested', 'mentioned'] }),
      ],
    }]
    expect(githubCounts(repos)).toEqual({ failing: 1, reviews: 2 })
  })

  it('treats a pull request without involvement as yours, as the server listed it', () => {
    expect(githubCounts([{ repo: 'o/r', pullRequests: [pr({ checks: { state: 'failure', passed: 0, failed: 1, total: 1, url: '' } })] }]))
      .toEqual({ failing: 1, reviews: 0 })
  })
})

describe('recentWrites', () => {
  it('keeps notes agents wrote, newest first, once per note', () => {
    const refs: NoteRef[] = [
      { path: 'a.md', sessionId: 's1', kind: 'read', atMs: 50 },
      { path: 'b.md', sessionId: 's1', kind: 'wrote', atMs: 40 },
      { path: 'c.md', sessionId: 's2', kind: 'wrote', atMs: 60 },
      { path: 'b.md', sessionId: 's2', kind: 'wrote', atMs: 70 },
      { path: 'd.md', sessionId: 's2', kind: 'wrote', atMs: 10 },
    ]
    expect(recentWrites(refs, 2).map(r => [r.path, r.sessionId])).toEqual([['b.md', 's2'], ['c.md', 's2']])
  })
})

describe('live work', () => {
  const agent = (over: object) => ({ sessionId: 's', status: 'active', working: false, lastActivity: '2026-12-19T10:00:00Z', ...over }) as never
  it('lists unfinished agents, most recently active first', () => {
    const list = liveAgents([
      agent({ sessionId: 'old', lastActivity: '2026-12-19T09:00:00Z' }),
      agent({ sessionId: 'done', status: 'finished' }),
      agent({ sessionId: 'new', lastActivity: '2026-12-19T11:00:00Z' }),
    ], 5)
    expect(list.map(a => a.sessionId)).toEqual(['new', 'old'])
  })

  it('names the status in words', () => {
    expect(liveStatus(agent({ working: true }))).toEqual({ tone: 'working', label: 'Working' })
    // An open tool call counts as working on the server, also while a prompt holds it.
    expect(liveStatus(agent({ working: true, awaitingTerminalPermission: true }))).toEqual({ tone: 'waiting', label: 'Waiting' })
    expect(liveStatus(agent({ status: 'waiting', waitingFor: 'permission', awaitingTerminalPermission: true }))).toEqual({ tone: 'waiting', label: 'Waits for a permission' })
    expect(liveStatus(agent({ status: 'waiting' }))).toEqual({ tone: 'idle', label: 'Your turn' })
    expect(liveStatus(agent({ errorState: 'rate_limited' }))).toEqual({ tone: 'error', label: 'Error' })
    expect(liveStatus(agent({ status: 'idle' }))).toEqual({ tone: 'idle', label: 'Idle' })
    expect(liveStatus(agent({}))).toEqual({ tone: 'idle', label: 'Your turn' })
  })
})

describe('labels', () => {
  it('names an agent by project and session title', () => {
    expect(agentLabel({ projectName: 'kontor', sessionTitle: 'fix hooks' } as never)).toBe('kontor · fix hooks')
    expect(agentLabel({ projectName: 'kontor', pipelineTaskTitle: 'Task A' } as never)).toBe('kontor · Task A')
    expect(agentLabel({ projectName: 'kontor' } as never)).toBe('kontor')
  })
})
