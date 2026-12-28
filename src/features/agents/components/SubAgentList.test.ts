import type { SubAgent } from '@/types'
import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import SubAgentList from './SubAgentList.vue'

function makeSubagent(id: string, status: 'active' | 'completed'): SubAgent {
  return {
    id,
    type: 'subagent',
    status,
    currentAction: null,
    sessionFile: `/tmp/${id}.jsonl`,
    tokensUsed: 0,
    durationSeconds: 0,
    latestOutput: '',
  }
}

describe('subAgentList', () => {
  const activeAgents = [makeSubagent('active-1', 'active'), makeSubagent('active-2', 'active')]
  const completedAgents = Array.from({ length: 8 }, (_, i) => makeSubagent(`completed-${i}`, 'completed'))
  const longList = [...activeAgents, ...completedAgents]

  it('is one folded line that says how many there are and how many work', () => {
    const w = mount(SubAgentList, { props: { subagents: longList } })
    expect(w.findAll('details')).toHaveLength(1)
    expect(w.get('details').element.open).toBe(false)
    expect(w.get('summary').text()).toContain('10 subagents')
    expect(w.get('[data-testid="subagents-state"]').text()).toBe('2 working')
    expect(w.findAll('[data-testid="subagent-open"]')).toHaveLength(10)
  })

  it('reads as done once none works any more', () => {
    const w = mount(SubAgentList, { props: { subagents: [completedAgents[0]] } })
    expect(w.get('summary').text()).toContain('1 subagent')
    expect(w.get('[data-testid="subagents-state"]').text()).toBe('Done')
  })

  it('emits open from a row', async () => {
    const w = mount(SubAgentList, { props: { subagents: longList } })
    await w.get(`[aria-label="Open subagent ${completedAgents[0].id} transcript"]`).trigger('click')
    expect(w.emitted('open')?.[0]).toEqual([completedAgents[0]])
  })

  // Live updates bring a fresh array every few seconds; they must not fold back what the reader opened.
  it('stays open across updates', async () => {
    const w = mount(SubAgentList, { props: { subagents: activeAgents } })
    w.get('details').element.open = true
    await w.setProps({ subagents: longList })
    expect(w.get('details').element.open).toBe(true)
  })
})
