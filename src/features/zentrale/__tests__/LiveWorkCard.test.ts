import type { Agent } from '@/types'
import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ref } from 'vue'

const openFleetAgent = vi.fn()
const agents = ref<Partial<Agent>[]>([])
vi.mock('@/composables/crossLinks', () => ({ openFleetAgent }))
vi.mock('@/features/agents', () => ({ useAgents: () => ({ agents }) }))

const { default: LiveWorkCard } = await import('../LiveWorkCard.vue')

function agent(sessionId: string, status: Agent['status'] = 'active'): Partial<Agent> {
  return { sessionId, status, cwd: '/p', lastActivity: '2026-12-19T10:00:00Z', costEstimate: 0 }
}

describe('liveWorkCard', () => {
  it('counts the agents it can list and opens one in Fleet by its session id', async () => {
    agents.value = [...Array.from({ length: 6 }, (_, i) => agent(`s${i}`)), agent('done', 'finished')]
    const w = mount(LiveWorkCard)
    expect(w.findAll('[data-testid="zentrale-live-row"]')).toHaveLength(5)
    expect(w.get('[data-testid="zentrale-live-all"]').text()).toContain('All 6 live')
    await w.findAll('[data-testid="zentrale-live-row"]')[0]!.trigger('click')
    expect(openFleetAgent).toHaveBeenCalledWith('s0')
  })
})
