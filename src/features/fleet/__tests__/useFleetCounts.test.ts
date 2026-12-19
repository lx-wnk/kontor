import { describe, expect, it, vi } from 'vitest'
import { shallowRef } from 'vue'
import { useFleetCounts } from '../useFleetCounts'

const agents = shallowRef<any[]>([])
const sessions = shallowRef<any[]>([])

vi.mock('@/features/agents/composables/useAgents', () => ({
  useAgents: () => ({ agents }),
}))
vi.mock('@/features/cloud/composables/useCloudSessions', () => ({
  useCloudSessions: () => ({ sessions }),
}))

function agent(overrides: Record<string, unknown>) {
  return {
    sessionId: 's',
    provider: 'claude',
    projectName: 'p',
    status: 'active',
    working: true,
    lastActivity: new Date().toISOString(),
    lastTools: [],
    uptime: 0,
    costEstimate: 0,
    ...overrides,
  }
}

describe('useFleetCounts', () => {
  it('counts local agents that need you and every session in the fleet', () => {
    agents.value = [
      agent({ sessionId: 'a', pendingQuestion: { question: 'Q' } }),
      agent({ sessionId: 'b' }),
    ]
    sessions.value = [{ id: 'c1', sessionId: 'session_c1', spawnerId: 'sp', title: 't', lastError: '', lastMessage: '', lastMessageAt: null, createdAt: '2026-01-01T00:00:00Z', updatedAt: '2026-01-01T00:00:00Z', url: '' }]
    const { needsYou, total } = useFleetCounts()
    expect(needsYou.value).toBe(1)
    expect(total.value).toBe(3)
  })

  it('is zero without sessions', () => {
    agents.value = []
    sessions.value = []
    const { needsYou, total } = useFleetCounts()
    expect([needsYou.value, total.value]).toEqual([0, 0])
  })
})
