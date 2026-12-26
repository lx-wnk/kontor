import type { SessionInfo } from '@/composables/useSessions'
import { describe, expect, it } from 'vitest'
import { filterSessions, sessionOutcome, sessionWhere } from './historyRows'

function session(over: Partial<SessionInfo> = {}): SessionInfo {
  return {
    sessionId: 's1',
    projectPath: '/work/kontor',
    projectName: 'kontor',
    lastModified: '2026-12-18T10:00:00Z',
    model: null,
    firstPrompt: 'Fix the flaky stream test',
    lastResponse: null,
    totalInputTokens: 0,
    totalOutputTokens: 0,
    costEstimate: 0,
    costUnknown: false,
    isRunning: false,
    ...over,
  }
}

describe('filterSessions', () => {
  const all = [
    session({ sessionId: 'a' }),
    session({ sessionId: 'b', projectName: 'homepage', projectPath: '/work/homepage', firstPrompt: 'refactor hero' }),
    session({ sessionId: 'c', isRunning: true }),
  ]

  it('drops running sessions, which need no resume', () => {
    expect(filterSessions(all, '').map(s => s.sessionId)).toEqual(['a', 'b'])
  })

  it('matches project, path and prompt, ignoring case and padding', () => {
    expect(filterSessions(all, ' HOMEPAGE ').map(s => s.sessionId)).toEqual(['b'])
    expect(filterSessions(all, 'flaky').map(s => s.sessionId)).toEqual(['a'])
    expect(filterSessions(all, '/work/homepage').map(s => s.sessionId)).toEqual(['b'])
  })

  it('does not search the where-label or the outcome', () => {
    expect(filterSessions(all, 'this mac')).toHaveLength(0)
    expect(filterSessions(all, 'unknown')).toHaveLength(0)
    expect(filterSessions(all, 'finished')).toHaveLength(0)
  })
})

describe('where and outcome', () => {
  it('reads past sessions as local with an unknown outcome', () => {
    expect(sessionWhere(session())).toBe('This Mac')
    expect(sessionOutcome(session())).toEqual({ tone: 'idle', label: 'Unknown' })
  })
})
